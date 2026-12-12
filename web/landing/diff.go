package landing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Changes summarises what a revision changed, so an agent can describe the
// difference between versions and propose a rollback without diffing JSON.
// Sections are named by id, or by their JSON Pointer when they have none,
// followed by their type: "hero (text)".
type Changes struct {
	Added    []string `json:"added,omitempty"`
	Removed  []string `json:"removed,omitempty"`
	Modified []string `json:"modified,omitempty"`
	// Settings lists the changed page fields (title, seo, theme, ...).
	Settings []string `json:"settings,omitempty"`
	Summary  string   `json:"summary"`
}

// Diff compares two pages.
func Diff(old, cur Page) Changes {
	o, n := flatten(old.Sections), flatten(cur.Sections)
	var c Changes
	for k, s := range n {
		if os, ok := o[k]; !ok {
			c.Added = append(c.Added, s.label)
		} else if !bytes.Equal(os.sig, s.sig) {
			c.Modified = append(c.Modified, s.label)
		}
	}
	for k, s := range o {
		if _, ok := n[k]; !ok {
			c.Removed = append(c.Removed, s.label)
		}
	}
	for _, f := range []struct {
		name string
		a, b any
	}{
		{"title", old.Title, cur.Title}, {"description", old.Description, cur.Description},
		{"lang", old.Lang, cur.Lang}, {"theme", old.Theme, cur.Theme},
		{"seo", old.SEO, cur.SEO}, {"global", old.Global, cur.Global}, {"pixels", old.Pixels, cur.Pixels},
	} {
		if !bytes.Equal(mustJSON(f.a), mustJSON(f.b)) {
			c.Settings = append(c.Settings, f.name)
		}
	}
	sort.Strings(c.Added)
	sort.Strings(c.Removed)
	sort.Strings(c.Modified)
	var parts []string
	for _, p := range []struct {
		verb string
		list []string
	}{{"added", c.Added}, {"removed", c.Removed}, {"modified", c.Modified}} {
		if len(p.list) > 0 {
			parts = append(parts, fmt.Sprintf("%s %d section(s): %s", p.verb, len(p.list), strings.Join(p.list, ", ")))
		}
	}
	if len(c.Settings) > 0 {
		parts = append(parts, "changed "+strings.Join(c.Settings, ", "))
	}
	c.Summary = strings.Join(parts, "; ")
	if c.Summary == "" {
		c.Summary = "no changes"
	}
	return c
}

type flatSection struct {
	label string
	sig   []byte
}

func flatten(secs []Section) map[string]flatSection {
	out := map[string]flatSection{}
	var walk func([]Section, string)
	walk = func(list []Section, path string) {
		for i, s := range list {
			p := fmt.Sprintf("%s/%d", path, i)
			key := p
			if s.ID != "" {
				key = "#" + s.ID
			}
			own := s
			own.Children = nil
			label := strings.TrimPrefix(key, "#") + " (" + s.Type + ")"
			out[key] = flatSection{label: label, sig: mustJSON(own)}
			walk(s.Children, p+"/children")
		}
	}
	walk(secs, "/sections")
	return out
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
