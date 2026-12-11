package agent

import (
	"context"
	"net/url"
)

// SpecOverview is one spec in a list: where it stands and what it needs.
type SpecOverview struct {
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	State        string         `json:"state"`
	Approved     bool           `json:"approved"`
	Changed      bool           `json:"changed"`
	OK           bool           `json:"ok"`
	Summary      map[string]int `json:"summary"`
	Requirements int            `json:"requirements"`
	Questions    int            `json:"questions"`
	Unlinked     int            `json:"unlinked"`
	Link         string         `json:"link,omitempty"`
}

// CodeLink is where a requirement lives in the code.
type CodeLink struct {
	Type       string `json:"type"`
	Path       string `json:"path"`
	Repository string `json:"repository"`
}

// SpecRequirement is one requirement a spec compiles to.
type SpecRequirement struct {
	ID     string     `json:"id"`
	Type   string     `json:"type"`
	Text   string     `json:"text"`
	Status string     `json:"status"`
	Code   []CodeLink `json:"code"`
}

// Question is something the spec does not yet decide.
type Question struct {
	Text string `json:"text"`
}

// Spec is one spec as the core serves it.
type Spec struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	State           string `json:"state"`
	Source          string `json:"source"`
	CurrentRevision string `json:"current_revision"`
	Compiled        struct {
		OK           bool              `json:"ok"`
		Requirements []SpecRequirement `json:"requirements"`
		Questions    []Question        `json:"questions"`
	} `json:"compiled"`
}

// TestRun is what one run of a test suite said about requirements.
type TestRun struct {
	SourceRef string `json:"source_ref"`
	Revision  string `json:"revision"`
	Results   any    `json:"results"`
}

// Kept is which results a workspace kept, and which named nothing it knows.
type Kept struct {
	Recorded []string `json:"recorded"`
	Unknown  []string `json:"unknown"`
	Link     string   `json:"link,omitempty"`
}

type envelope[T any] struct {
	Data T `json:"data"`
}

// Specs is every spec on this machine.
func (c *Client) Specs(ctx context.Context) ([]SpecOverview, error) {
	found, err := get[envelope[[]SpecOverview]](ctx, c, "/api/specs", nil)
	return found.Data, err
}

// Spec is one spec, with what reviews and test runs found.
func (c *Client) Spec(ctx context.Context, id string) (Spec, error) {
	found, err := get[envelope[Spec]](ctx, c, "/api/specs/"+url.PathEscape(id), nil)
	return found.Data, err
}

// Results records a test run against this machine's requirements.
func (c *Client) Results(ctx context.Context, run TestRun) (Kept, error) {
	found, err := post[envelope[Kept]](ctx, c, "/api/requirements/results", run)
	return found.Data, err
}
