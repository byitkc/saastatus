package tui

import (
	"image/color"
	"sort"
	"strings"

	"github.com/byitkc/saastatus/internal/source"
)

// group is a section of the service list, in display order.
type group int

const (
	groupStarred group = iota
	groupCritical
	groupDegraded
	groupInfo
	groupUnreachable
	groupOperational
	groupChecking
)

func (g group) title() string {
	switch g {
	case groupStarred:
		return "★ STARRED"
	case groupCritical:
		return "CRITICAL"
	case groupDegraded:
		return "DEGRADED"
	case groupInfo:
		return "INFO"
	case groupUnreachable:
		return "UNREACHABLE"
	case groupOperational:
		return "OPERATIONAL"
	default:
		return "CHECKING"
	}
}

func (s styles) groupTone(g group) color.Color {
	switch g {
	case groupStarred:
		return s.star
	case groupCritical:
		return s.critical
	case groupDegraded:
		return s.major
	case groupInfo:
		return s.maintenance
	case groupUnreachable:
		return s.unknown
	case groupOperational:
		return s.ok
	default:
		return s.purple
	}
}

// id is the group's name in --json output.
func (g group) id() string {
	if g == groupStarred {
		return "starred"
	}
	return strings.ToLower(g.title())
}

// groupOf is the section st is listed in: starred pages are pinned above every status.
func groupOf(st source.Status, starred bool) group {
	if starred {
		return groupStarred
	}
	switch st.Indicator {
	case source.Critical:
		return groupCritical
	case source.Major, source.Minor:
		return groupDegraded
	case source.Maintenance:
		return groupInfo
	case source.None:
		return groupOperational
	}
	if st.Error != "" {
		return groupUnreachable
	}
	return groupChecking
}

// order returns a copy of statuses in list order: by section, then worst first, then by name.
func order(statuses []source.Status, starred func(id string) bool) []source.Status {
	sorted := append([]source.Status(nil), statuses...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if ga, gb := groupOf(a, starred(a.ID)), groupOf(b, starred(b.ID)); ga != gb {
			return ga < gb
		}
		if a.Indicator.Rank() != b.Indicator.Rank() {
			return a.Indicator.Rank() < b.Indicator.Rank()
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return sorted
}

// section is a run of consecutive statuses in one group.
type section struct {
	group      group
	start, end int // statuses[start:end]
}

// sections splits ordered statuses into their groups.
func sections(statuses []source.Status, starred func(id string) bool) []section {
	var out []section
	for i, st := range statuses {
		g := groupOf(st, starred(st.ID))
		if n := len(out); n > 0 && out[n-1].group == g {
			out[n-1].end = i + 1
			continue
		}
		out = append(out, section{group: g, start: i, end: i + 1})
	}
	return out
}
