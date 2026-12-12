package source

import (
	"errors"
	"regexp"
	"strings"
)

// Filter limits a page to the components a source's `components` patterns name, e.g. one
// region's: other affected components are hidden, and so are incidents that affect only those.
type Filter struct {
	patterns []*regexp.Regexp
}

// NewFilter compiles component patterns: case-insensitive, `*` matches any text, and a pattern
// matches a whole component name or, for a "Group / Component" name, its group. No patterns is
// a nil Filter, which shows everything.
func NewFilter(patterns []string) (*Filter, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	f := &Filter{}
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, errors.New("empty component pattern")
		}
		expr := "(?i)^" + strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, ".*") + "$"
		f.patterns = append(f.patterns, regexp.MustCompile(expr))
	}
	return f, nil
}

// String is the compiled patterns, one per line; "" for a nil Filter. Filters built from the
// same patterns have the same String.
func (f *Filter) String() string {
	if f == nil {
		return ""
	}
	exprs := make([]string, len(f.patterns))
	for i, re := range f.patterns {
		exprs[i] = re.String()
	}
	return strings.Join(exprs, "\n")
}

// Shows reports whether the component called name is shown.
func (f *Filter) Shows(name string) bool {
	if f == nil {
		return true
	}
	group, _, grouped := strings.Cut(name, " / ")
	for _, re := range f.patterns {
		if re.MatchString(name) || grouped && re.MatchString(group) {
			return true
		}
	}
	return false
}

// Apply drops the affected components f hides, and the incidents whose components are all
// hidden, counting both in Hidden. When that leaves nothing wrong to show, the page counts as
// operational: its trouble is all elsewhere.
func (f *Filter) Apply(r Report) Report {
	if f == nil {
		return r
	}
	var components []Component
	for _, c := range r.Components {
		if f.Shows(c.Name) {
			components = append(components, c)
		} else {
			r.Hidden++
		}
	}
	var incidents []Incident
	for _, i := range r.Incidents {
		shown := len(i.Components) == 0 // an incident that names no components can't be ruled out
		for _, name := range i.Components {
			shown = shown || f.Shows(name)
		}
		if shown {
			incidents = append(incidents, i)
		} else {
			r.Hidden++
		}
	}
	r.Components, r.Incidents = components, incidents
	if r.Hidden > 0 && r.Indicator != None && len(components) == 0 && len(incidents) == 0 {
		r.Indicator = None
		r.Description = "Operational in the components you watch"
	}
	return r
}
