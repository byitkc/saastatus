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
	m := New(cfg, nil, nil, stars, emptySet(t))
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

func emptySet(t *testing.T) *state.Set {
	t.Helper()
	s, err := state.LoadHidden(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pressCode(t *testing.T, m Model, code rune) Model {
	t.Helper()
	next, _ := m.Update(tea.KeyPressMsg{Code: code})
	return next.(Model)
}

// shown describes the selected page's shown incidents by id, ">" on the details cursor.
func shown(m Model) []string {
	st, _ := m.current()
	incs, _ := m.shownIncidents(st)
	var out []string
	for i, inc := range incs {
		if m.focus && i == m.incident {
			out = append(out, ">"+inc.ID)
		} else {
			out = append(out, inc.ID)
		}
	}
	return out
}

func TestIncidentNavigationAndHiding(t *testing.T) {
	crit := st("Crit", source.Critical, "")
	for _, id := range []string{"a", "b", "c"} {
		crit.Incidents = append(crit.Incidents, source.Incident{ID: id, Name: "Incident " + id, URL: "https://Crit/" + id})
	}
	ops := st("Ops", source.None, "")
	dir := t.TempDir()
	hidden, err := state.LoadHidden(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Sources: []source.Entry{crit.Entry, ops.Entry}}
	m := New(cfg, nil, nil, emptySet(t), hidden)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	poll := func(statuses ...source.Status) {
		t.Helper()
		next, _ := m.Update(polledMsg{statuses: statuses, at: time.Now()})
		m = next.(Model)
	}
	poll(crit, ops)
	check := func(step string, want ...string) {
		t.Helper()
		if got := shown(m); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %q, want %q", step, got, want)
		}
	}

	m = pressCode(t, m, tea.KeyTab)
	check("tab", ">a", "b", "c")
	m = press(t, m, "j")
	check("down", "a", ">b", "c")

	// Hiding drops the incident and lands on the next one; the hide is saved.
	m = press(t, m, "x")
	check("hide b", "a", ">c")
	if reloaded, _ := state.LoadHidden(dir); !reloaded.Has(incidentKey(crit, crit.Incidents[1])) {
		t.Fatal("hiding b was not saved")
	}
	m = press(t, m, "j")
	check("down past the end", "a", ">c")
	m = press(t, m, "g")
	check("top", ">a", "c")
	m = press(t, m, "G")
	check("bottom", "a", ">c")

	// Revealing keeps the cursor on its incident; x on a revealed one unhides it.
	m = press(t, m, "H")
	check("reveal", "a", "b", ">c")
	m = press(t, press(t, m, "k"), "x")
	m = press(t, m, "H")
	check("unhide b, conceal", "a", ">b", "c")
	m = press(t, m, "x")
	check("hide b again", "a", ">c")

	// esc gives the list the keyboard back: j moves the list, not the incidents.
	m = pressCode(t, m, tea.KeyEscape)
	if m.focus {
		t.Fatal("esc kept the focus on the incidents")
	}

	// A failed check keeps the hide; a check that no longer reports b forgets it.
	poll(st("Crit", source.Unknown, "HTTP 500"), ops)
	if !hidden.Has(incidentKey(crit, crit.Incidents[1])) {
		t.Fatal("a failed check pruned b")
	}
	poll(crit, ops)
	check("b still hidden", "a", "c")
	resolved := crit
	resolved.Incidents = []source.Incident{crit.Incidents[0], crit.Incidents[2]}
	poll(resolved, ops)
	if reloaded, _ := state.LoadHidden(dir); reloaded.Has(incidentKey(crit, crit.Incidents[1])) {
		t.Fatal("b was not pruned once resolved")
	}

	// A page without incidents can't take the keyboard.
	m = press(t, m, "G")
	m = pressCode(t, m, tea.KeyTab)
	if m.focus {
		t.Fatal("tab focused a page without incidents")
	}
}

func TestIncidentCursorFollowsPolls(t *testing.T) {
	crit := st("Crit", source.Critical, "")
	crit.Incidents = []source.Incident{{ID: "a"}, {ID: "b"}}
	m := New(config.Config{Sources: []source.Entry{crit.Entry}}, nil, nil, emptySet(t), emptySet(t))
	next, _ := m.Update(polledMsg{statuses: []source.Status{crit}, at: time.Now()})
	m = press(t, pressCode(t, next.(Model), tea.KeyTab), "j")

	// A new incident above b keeps the cursor on b.
	crit.Incidents = []source.Incident{{ID: "new"}, {ID: "a"}, {ID: "b"}}
	next, _ = m.Update(polledMsg{statuses: []source.Status{crit}, at: time.Now()})
	m = next.(Model)
	if got := shown(m); !reflect.DeepEqual(got, []string{"new", "a", ">b"}) {
		t.Fatalf("after a new incident: %q", got)
	}
	// Every incident resolving returns the keyboard to the list.
	crit.Incidents, crit.Indicator = nil, source.None
	next, _ = m.Update(polledMsg{statuses: []source.Status{crit}, at: time.Now()})
	if next.(Model).focus {
		t.Fatal("focus kept with no incidents left")
	}
}
