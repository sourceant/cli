// Package junit reads which requirements a JUnit report proves or disproves.
//
// A test names the requirements it checks, either as a requirement property
// (pytest's record_property("requirement", "FR-Invite.send")) or as [ID] in its
// name. A test that names none is not counted for any requirement. These are
// the same rules the core applies, so a report reads the same either way.
package junit

import (
	"encoding/xml"
	"io"
	"regexp"
	"strings"
)

// Outcome is what the tests naming one requirement came to.
type Outcome struct {
	RequirementID string   `json:"requirement_id"`
	Outcome       string   `json:"outcome"`
	Tests         []string `json:"tests"`
}

var inName = regexp.MustCompile(`\[([A-Za-z][\w.-]*)\]`)

type property struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type testcase struct {
	Name       string     `xml:"name,attr"`
	Classname  string     `xml:"classname,attr"`
	Properties []property `xml:"properties>property"`
	Skipped    *struct{}  `xml:"skipped"`
	Failure    *struct{}  `xml:"failure"`
	Error      *struct{}  `xml:"error"`
}

// Outcomes reads a report: failed where any test naming a requirement failed.
func Outcomes(report io.Reader) ([]Outcome, error) {
	decoder := xml.NewDecoder(report)
	var order []string
	byID := map[string]*Outcome{}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "testcase" {
			continue
		}
		var one testcase
		if err := decoder.DecodeElement(&one, &start); err != nil {
			return nil, err
		}
		if one.Skipped != nil {
			continue
		}
		failed := one.Failure != nil || one.Error != nil
		var parts []string
		for _, part := range []string{one.Classname, one.Name} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		test := strings.Join(parts, "::")
		for _, id := range named(one) {
			entry, seen := byID[id]
			if !seen {
				entry = &Outcome{RequirementID: id, Outcome: "passed"}
				byID[id] = entry
				order = append(order, id)
			}
			entry.Tests = append(entry.Tests, test)
			if failed {
				entry.Outcome = "failed"
			}
		}
	}
	out := make([]Outcome, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out, nil
}

func named(one testcase) []string {
	var ids []string
	for _, prop := range one.Properties {
		if prop.Name == "requirement" || prop.Name == "requirements" {
			for _, id := range strings.Split(prop.Value, ",") {
				ids = append(ids, strings.TrimSpace(id))
			}
		}
	}
	for _, match := range inName.FindAllStringSubmatch(one.Name, -1) {
		ids = append(ids, match[1])
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}
