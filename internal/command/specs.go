package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/sourceant/cli/internal/agent"
	"github.com/sourceant/cli/internal/cloud"
	"github.com/sourceant/cli/internal/install"
	"github.com/sourceant/cli/internal/junit"
	"github.com/sourceant/cli/internal/presentation"
	"github.com/spf13/cobra"
)

// EnvCloudToken signs in for one command without saving anything.
const EnvCloudToken = "SOURCEANT_CLOUD_TOKEN"

// specView is one spec, the same whether it came from this machine or the cloud.
type specView struct {
	ID           string                  `json:"id"`
	Title        string                  `json:"title"`
	State        string                  `json:"state"`
	Link         string                  `json:"link"`
	Source       string                  `json:"source,omitempty"`
	Requirements []agent.SpecRequirement `json:"requirements"`
	Questions    []agent.Question        `json:"questions"`
}

type cloudList struct {
	Specs []agent.SpecOverview `json:"specs"`
	Link  string               `json:"link"`
}

func (o *options) cloud() (*cloud.Client, error) {
	saved, err := install.Load(install.ConfigPath())
	if err != nil {
		return nil, err
	}
	token := os.Getenv(EnvCloudToken)
	if token == "" {
		token = saved.Cloud.Token
	}
	host := saved.Cloud.URL
	if host == "" {
		host = cloud.DefaultURL
	}
	return cloud.New(host, token, o.timeout)
}

func (o *options) page(id string) string {
	base := strings.TrimRight(o.agentURL, "/") + "/requirements"
	if id == "" {
		return base
	}
	return base + "/" + url.PathEscape(id)
}

func loginCommand(opts *options) *cobra.Command {
	var token, host string
	command := &cobra.Command{
		Use:   "login",
		Short: "Work with a hosted workspace from this machine",
		Long: "Saves a token from Settings → MCP → Access tokens in the dashboard, so specs and test\n" +
			"results can move between this machine and the cloud. The token needs the Read permission\n" +
			"to list and read specs, and the Requirements permission to push specs and record results.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if token == "" {
				return errors.New("pass --token, created under Settings → MCP → Access tokens in the dashboard")
			}
			client, err := cloud.New(host, token, opts.timeout)
			if err != nil {
				return err
			}
			var listed cloudList
			if err := client.Call(cmd.Context(), "list_specs", map[string]any{"scope": map[string]any{}}, &listed); err != nil {
				return err
			}
			if err := install.SaveCloud(install.Cloud{URL: strings.TrimRight(host, "/"), Token: token}); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Signed in to %s. %s there.\n", host,
				presentation.Count(len(listed.Specs), "spec", "specs"))
			return nil
		},
	}
	command.Flags().StringVar(&token, "token", "", "An MCP token from the dashboard")
	command.Flags().StringVar(&host, "host", cloud.DefaultURL, "The MCP address shown with the token in the dashboard")
	return command
}

func specsCommand(opts *options) *cobra.Command {
	var inCloud bool
	command := &cobra.Command{
		Use:   "specs",
		Short: "Specs and how their requirements stand",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			listed, link, err := opts.listSpecs(cmd.Context(), inCloud)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if opts.asJSON {
				return printJSON(out, listed)
			}
			if len(listed) == 0 {
				_, _ = fmt.Fprintf(out, "No specs yet. Ask your coding agent to draft one, then read it at %s\n", link)
				return nil
			}
			rows := make([][]string, 0, len(listed))
			for _, one := range listed {
				rows = append(rows, []string{one.ID, standing(one), one.Title})
			}
			presentation.Table(out, []string{"SPEC", "STANDING", "TITLE"}, rows)
			_, _ = fmt.Fprintf(out, "\n%s\n", link)
			return nil
		},
	}
	command.Flags().BoolVar(&inCloud, "cloud", false, "The hosted workspace instead of this machine")
	return command
}

func (o *options) listSpecs(ctx context.Context, inCloud bool) ([]agent.SpecOverview, string, error) {
	if inCloud {
		client, err := o.cloud()
		if err != nil {
			return nil, "", err
		}
		var listed cloudList
		err = client.Call(ctx, "list_specs", map[string]any{"scope": map[string]any{}}, &listed)
		return listed.Specs, listed.Link, err
	}
	listed, err := o.client().Specs(ctx)
	if err != nil {
		return nil, "", err
	}
	for index := range listed {
		listed[index].Link = o.page(listed[index].ID)
	}
	return listed, o.page(""), nil
}

// standing is the one thing worth knowing about a spec in a list.
func standing(one agent.SpecOverview) string {
	switch {
	case !one.OK:
		return "does not compile"
	case !one.Approved:
		return "waiting for approval"
	case one.Summary["not_met"] > 0:
		return fmt.Sprintf("%d failing", one.Summary["not_met"])
	case one.Changed:
		return "changed since approval"
	}
	return fmt.Sprintf("%d of %d met", one.Summary["met"], one.Requirements)
}

func specCommand(opts *options) *cobra.Command {
	var inCloud, openIt bool
	command := &cobra.Command{
		Use:   "spec <id>",
		Short: "One spec's requirements, and where to read it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			view, err := opts.readSpec(cmd.Context(), args[0], inCloud)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if opts.asJSON {
				return printJSON(out, view)
			}
			printSpec(out, view)
			if openIt {
				if err := open(view.Link); err != nil {
					_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Could not open a browser. Follow the address above.")
				}
			}
			return nil
		},
	}
	command.Flags().BoolVar(&inCloud, "cloud", false, "The hosted workspace instead of this machine")
	command.Flags().BoolVar(&openIt, "open", false, "Open it in the browser")
	command.AddCommand(pushCommand(opts))
	return command
}

func (o *options) readSpec(ctx context.Context, id string, inCloud bool) (specView, error) {
	if inCloud {
		client, err := o.cloud()
		if err != nil {
			return specView{}, err
		}
		var view specView
		err = client.Call(ctx, "get_spec", map[string]any{"scope": map[string]any{}, "id": id}, &view)
		return view, err
	}
	found, err := o.client().Spec(ctx, id)
	if err != nil {
		return specView{}, err
	}
	return specView{
		ID:           found.ID,
		Title:        found.Title,
		State:        found.State,
		Link:         o.page(found.ID),
		Source:       found.Source,
		Requirements: found.Compiled.Requirements,
		Questions:    found.Compiled.Questions,
	}, nil
}

var statusWords = map[string]string{
	"met":       "met",
	"not_met":   "failing",
	"pending":   "no test result",
	"simulated": "scenario only",
	"uncovered": "no scenario",
}

func printSpec(out io.Writer, view specView) {
	_, _ = fmt.Fprintf(out, "%s (%s)\n\n", view.Title, view.State)
	rows := [][]string{}
	for _, one := range view.Requirements {
		if one.Type != "functional" {
			continue
		}
		status := statusWords[one.Status]
		if status == "" {
			status = one.Status
		}
		where := "-"
		if len(one.Code) > 0 {
			where = one.Code[0].Path
			if more := len(one.Code) - 1; more > 0 {
				where += fmt.Sprintf(" +%d", more)
			}
		}
		rows = append(rows, []string{status, one.ID, where})
	}
	presentation.Table(out, []string{"STATUS", "REQUIREMENT", "CODE"}, rows)
	if len(view.Questions) > 0 {
		_, _ = fmt.Fprintf(out, "\n%s open:\n", presentation.Count(len(view.Questions), "question", "questions"))
		for _, one := range view.Questions {
			_, _ = fmt.Fprintf(out, "  %s\n", one.Text)
		}
	}
	_, _ = fmt.Fprintf(out, "\n%s\n", view.Link)
}

func pushCommand(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "push <id>",
		Short: "Copy a spec from this machine to the hosted workspace",
		Long:  "A changed spec arrives as a draft. Approve it on the web before reviews there check against it.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			local, err := opts.readSpec(cmd.Context(), args[0], false)
			if err != nil {
				return err
			}
			client, err := opts.cloud()
			if err != nil {
				return err
			}
			var pushed specView
			if err := client.Call(cmd.Context(), "put_spec", map[string]any{
				"scope":  map[string]any{},
				"id":     local.ID,
				"source": local.Source,
			}, &pushed); err != nil {
				return err
			}
			if opts.asJSON {
				return printJSON(cmd.OutOrStdout(), pushed)
			}
			if pushed.State == "approved" {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Pushed %s. It is still approved, since what it does has not changed. It is at\n%s\n", pushed.ID, pushed.Link)
				return nil
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Pushed %s as a draft. Read and approve it at\n%s\n", pushed.ID, pushed.Link)
			return nil
		},
	}
}

func verifyCommand(opts *options) *cobra.Command {
	var reports []string
	var inCloud bool
	var source, revision string
	command := &cobra.Command{
		Use:   "verify --junit <report>...",
		Short: "Record a test run against the requirements its tests name",
		Long: "A test names a requirement with a requirement property or [ID] in its name.\n" +
			"Exits 1 when any named requirement failed.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(reports) == 0 {
				return errors.New("pass at least one --junit report")
			}
			outcomes, err := readReports(reports)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(outcomes) == 0 {
				_, _ = fmt.Fprintln(out, "No test in these reports names a requirement. Name one with [ID] in the test name.")
				return nil
			}
			if source == "" {
				source = defaultSource(reports)
			}
			kept, err := opts.record(cmd.Context(), inCloud, agent.TestRun{SourceRef: source, Revision: revision, Results: outcomes})
			if err != nil {
				return err
			}
			if opts.asJSON {
				if err := printJSON(out, kept); err != nil {
					return err
				}
			} else {
				printVerified(out, outcomes, kept)
			}
			for _, one := range outcomes {
				if one.Outcome == "failed" {
					return failing{}
				}
			}
			return nil
		},
	}
	command.Flags().StringArrayVar(&reports, "junit", nil, "A JUnit XML report; repeat for several")
	command.Flags().BoolVar(&inCloud, "cloud", false, "Record in the hosted workspace instead of this machine")
	command.Flags().StringVar(&source, "source", "", "What ran the tests, such as a CI job URL")
	command.Flags().StringVar(&revision, "revision", "", "The commit the tests ran on")
	return command
}

func readReports(paths []string) ([]junit.Outcome, error) {
	byID := map[string]int{}
	var all []junit.Outcome
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		outcomes, err := junit.Outcomes(file)
		_ = file.Close()
		if err != nil {
			return nil, fmt.Errorf("%s is not a JUnit report: %w", path, err)
		}
		for _, one := range outcomes {
			at, seen := byID[one.RequirementID]
			if !seen {
				byID[one.RequirementID] = len(all)
				all = append(all, one)
				continue
			}
			all[at].Tests = append(all[at].Tests, one.Tests...)
			if one.Outcome == "failed" {
				all[at].Outcome = "failed"
			}
		}
	}
	return all, nil
}

func defaultSource(reports []string) string {
	if run := os.Getenv("GITHUB_RUN_ID"); run != "" {
		return fmt.Sprintf("%s/%s/actions/runs/%s", os.Getenv("GITHUB_SERVER_URL"), os.Getenv("GITHUB_REPOSITORY"), run)
	}
	return "sourceant verify " + strings.Join(reports, " ")
}

func (o *options) record(ctx context.Context, inCloud bool, run agent.TestRun) (agent.Kept, error) {
	if !inCloud {
		kept, err := o.client().Results(ctx, run)
		if kept.Link == "" {
			kept.Link = o.page("")
		}
		return kept, err
	}
	client, err := o.cloud()
	if err != nil {
		return agent.Kept{}, err
	}
	var kept agent.Kept
	err = client.Call(ctx, "record_test_results", map[string]any{
		"scope":      map[string]any{},
		"source_ref": run.SourceRef,
		"revision":   run.Revision,
		"results":    run.Results,
	}, &kept)
	return kept, err
}

func printVerified(out io.Writer, outcomes []junit.Outcome, kept agent.Kept) {
	unknown := map[string]bool{}
	for _, id := range kept.Unknown {
		unknown[id] = true
	}
	rows := make([][]string, 0, len(outcomes))
	failed := 0
	for _, one := range outcomes {
		if one.Outcome == "failed" {
			failed++
		}
		note := presentation.Count(len(one.Tests), "test", "tests")
		if unknown[one.RequirementID] {
			note = "no approved requirement by this name"
		}
		rows = append(rows, []string{one.Outcome, one.RequirementID, note})
	}
	presentation.Table(out, nil, rows)
	summary := fmt.Sprintf("%d recorded", len(kept.Recorded))
	if failed > 0 {
		summary += fmt.Sprintf(", %d failing", failed)
	}
	if len(kept.Unknown) > 0 {
		summary += fmt.Sprintf(", %d unknown", len(kept.Unknown))
	}
	_, _ = fmt.Fprintf(out, "\n%s.\n%s\n", summary, kept.Link)
}

func printJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// failing ends a run whose tests disproved a requirement, after saying so.
type failing struct{}

func (failing) Error() string { return "" }

func (failing) code() int { return 1 }
