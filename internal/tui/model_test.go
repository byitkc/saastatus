package tui

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
)

func st(name string, ind source.Indicator, err string) source.Status {
	return source.Status{
		Entry:  source.Entry{ID: "statuspage https://" + name, Kind: "statuspage", URL: "https://" + name},
		Report: source.Report{Name: name, Indicator: ind},
		Error:  err,
	}
}

// lines describes the list as text: "# TITLE n" headers, page names, ">" on the selection.
func lines(m Model) []string {
	var out []string
	for i, it := range m.items {
		line := m.statuses[max(it.status, 0)].Name
		if it.header {
			line = fmt.Sprintf("# %s %d", it.group.title(), it.count)
		}
		if i == m.cursor {
			line = ">" + line
		}
		out = append(out, line)
	}
	return out
}

func press(t *testing.T, m Model, k string) Model {
	t.Helper()
	next, _ := m.Update(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
	return next.(Model)
}

func TestListSectionsStarsAndFold(t *testing.T) {
	statuses := []source.Status{
		st("Ops2", source.None, ""),
		st("Minor", source.Minor, ""),
		st("Down", source.Unknown, "HTTP 500"),
		st("Crit", source.Critical, ""),
		st("Maint", source.Maintenance, ""),
		st("Major", source.Major, ""),
		st("Ops1", source.None, ""),
	}
	stars, err := state.LoadStars(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var cfg config.Config
	for _, s := range statuses {
		cfg.Sources = append(cfg.Sources, s.Entry)
	}
	m := New(cfg, nil, nil, stars)
	next, _ := m.Update(polledMsg{statuses: statuses, at: time.Now()})
	m = next.(Model)

	want := []string{
		"# CRITICAL 1", ">Crit",
		"# DEGRADED 2", "Major", "Minor",
		"# INFO 1", "Maint",
		"# UNREACHABLE 1", "Down",
		"# OPERATIONAL 2",
	}
	if got := lines(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("after first poll:\n got %q\nwant %q", got, want)
	}

	// Unfold, star the last operational page: it moves to the top and stays selected.
	m = press(t, press(t, m, "c"), "G")
	if got := lines(m); got[len(got)-1] != ">Ops2" {
		t.Fatalf("bottom after unfolding: %q", got)
	}
	m = press(t, m, "s")
	if !stars.Has(statuses[0].ID) {
		t.Fatal("s did not star Ops2")
	}
	m = press(t, m, "c") // fold again
	want = []string{
		"# ★ STARRED 1", ">Ops2",
		"# CRITICAL 1", "Crit",
		"# DEGRADED 2", "Major", "Minor",
		"# INFO 1", "Maint",
		"# UNREACHABLE 1", "Down",
		"# OPERATIONAL 1",
	}
	if got := lines(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("starred and folded:\n got %q\nwant %q", got, want)
	}

	// Unstarring folds the page away; the selection moves to the folded header.
	m = press(t, m, "s")
	if got := lines(m); got[len(got)-1] != "># OPERATIONAL 2" {
		t.Fatalf("after unstarring: %q", got)
	}
	// The folded header is selectable from the keyboard and unfolds onto its first page.
	m = press(t, press(t, m, "g"), "G")
	if m.selected != operationalKey {
		t.Fatalf("G selected %q, want the folded header", m.selected)
	}
	m = press(t, m, "c")
	if got := lines(m); got[len(got)-2] != ">Ops1" {
		t.Fatalf("after unfolding from the header: %q", got)
	}
}
