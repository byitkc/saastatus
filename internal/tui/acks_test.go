package tui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/notify"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
	"github.com/charmbracelet/x/ansi"
)

func incident(id, impact string, updated time.Time) source.Incident {
	return source.Incident{ID: id, Name: "Incident " + id, Status: "identified", Impact: impact, UpdatedAt: updated}
}

func TestAckMovesPageToAcknowledged(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	crit := st("Crit", source.Critical, "")
	crit.Incidents = []source.Incident{incident("a", "critical", t0), incident("b", "major", t0)}
	maint := st("Maint", source.Maintenance, "")
	maint.Incidents = []source.Incident{incident("m", "maintenance", time.Time{})}
	ops := st("Ops", source.None, "")
	dir := t.TempDir()
	acks, err := state.LoadAcks(dir)
	if err != nil {
		t.Fatal(err)
	}
	marks := Marks{Stars: emptySet(t), Hidden: emptySet(t), Acks: acks}
	cfg := config.Config{Sources: []source.Entry{crit.Entry, maint.Entry, ops.Entry}}
	m := New(cfg, nil, nil, marks, emptySettings(t), emptySnapshot(t))
	next, _ := m.Update(polledMsg{statuses: []source.Status{crit, maint, ops}, at: t0})
	m = next.(Model)

	// One of two acknowledged: the page stays put.
	m = press(t, pressCode(t, m, tea.KeyTab), "a")
	if got := lines(m)[:2]; !reflect.DeepEqual(got, []string{"# CRITICAL 1", ">Crit"}) {
		t.Fatalf("after one ack: %q", lines(m))
	}
	// The second moves it above Operational, unfolded and still selected.
	m = press(t, press(t, m, "j"), "a")
	want := []string{"# INFO 1", "Maint", "# ACKNOWLEDGED 1", ">Crit", "# OPERATIONAL 1"}
	if got := lines(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("fully acknowledged:\n got %q\nwant %q", got, want)
	}
	if reloaded, _ := state.LoadAcks(dir); len(reloaded.IDs()) != 2 {
		t.Fatalf("saved acks = %v", reloaded.IDs())
	}

	// a on the list acknowledges a whole page, maintenance included, and again takes it back.
	m = press(t, pressCode(t, m, tea.KeyEscape), "g")
	m = press(t, m, "a")
	want = []string{"# ACKNOWLEDGED 2", "Crit", ">Maint", "# OPERATIONAL 1"}
	if got := lines(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("page acknowledged from the list:\n got %q\nwant %q", got, want)
	}
	m = press(t, m, "a")
	if got := lines(m)[:2]; !reflect.DeepEqual(got, []string{"# INFO 1", ">Maint"}) {
		t.Fatalf("page unacknowledged from the list: %q", lines(m))
	}

	// Starred and fully acknowledged: pinned, with a muted bell.
	m = press(t, press(t, m, "j"), "s")
	if got := lines(m)[:2]; !reflect.DeepEqual(got, []string{"# STARRED 1", "Crit"}) {
		t.Fatalf("starred: %q", lines(m))
	}
	if row := ansi.Strip(m.row(crit, 40, false)); !strings.Contains(row, mutedBell) {
		t.Fatalf("starred, fully acknowledged row lacks the bell: %q", row)
	}
	if row := ansi.Strip(m.row(maint, 40, false)); strings.Contains(row, mutedBell) {
		t.Fatalf("unacknowledged row has the bell: %q", row)
	}
}

func TestHiddenCountsAsAcknowledged(t *testing.T) {
	crit := st("Crit", source.Critical, "")
	crit.Incidents = []source.Incident{incident("a", "critical", time.Time{}), incident("b", "critical", time.Time{})}
	m := New(config.Config{Sources: []source.Entry{crit.Entry}}, nil, nil, emptyMarks(t), emptySettings(t), emptySnapshot(t))
	next, _ := m.Update(polledMsg{statuses: []source.Status{crit}, at: time.Now()})
	m = press(t, press(t, press(t, pressCode(t, next.(Model), tea.KeyTab), "a"), "j"), "x")
	if got := lines(m); !reflect.DeepEqual(got, []string{"# ACKNOWLEDGED 1", ">Crit"}) {
		t.Fatalf("one acknowledged, one hidden: %q", got)
	}
}

func TestAcksLapse(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	page := st("Crit", source.Critical, "")
	page.Incidents = []source.Incident{
		incident("same", "major", t0),
		incident("updated", "major", t0),
		incident("escalated", "minor", time.Time{}), // no update time: escalation still ends it
		incident("status", "major", time.Time{}),
		incident("cleared", "major", t0),
	}
	other := st("Other", source.Major, "")
	other.Incidents = []source.Incident{incident("x", "major", t0)}
	dir := t.TempDir()
	acks, err := state.LoadAcks(dir)
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]state.Ack{}
	for _, s := range []source.Status{page, other} {
		for _, inc := range s.Incidents {
			set[incidentKey(s, inc)] = ackOf(inc)
		}
	}
	if err := acks.Change(set, nil); err != nil {
		t.Fatal(err)
	}
	m := New(config.Config{}, nil, nil, Marks{Stars: emptySet(t), Hidden: emptySet(t), Acks: acks}, emptySettings(t), emptySnapshot(t))

	now := page
	now.Incidents = []source.Incident{
		incident("same", "major", t0),
		incident("updated", "major", t0.Add(time.Minute)),
		incident("escalated", "critical", time.Time{}),
		{ID: "status", Name: "Incident status", Status: "monitoring", Impact: "major"},
	}
	failed := st("Other", source.Unknown, "HTTP 500")
	events, err := m.reconcileAcks([]source.Status{now, failed})
	if err != nil {
		t.Fatal(err)
	}

	want := []notify.Event{{
		Page: page.ID, Title: "Crit: 3 acknowledged incidents changed",
		Body: "Incident updated; Incident escalated; Incident status",
	}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events:\n got %+v\nwant %+v", events, want)
	}
	reloaded, err := state.LoadAcks(dir)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, id := range []string{"same", "updated", "escalated", "status", "cleared"} {
		if _, ok := reloaded.Get(incidentKey(page, source.Incident{ID: id})); ok {
			kept = append(kept, id)
		}
	}
	if !reflect.DeepEqual(kept, []string{"same"}) {
		t.Errorf("kept %q; want only the unchanged one (cleared is forgotten silently)", kept)
	}
	if _, ok := reloaded.Get(incidentKey(other, other.Incidents[0])); !ok {
		t.Error("a failed check dropped its page's acknowledgement")
	}

	// One lapse names its reason.
	now.Incidents = []source.Incident{incident("same", "critical", t0)}
	events, _ = m.reconcileAcks([]source.Status{now})
	if len(events) != 1 || events[0].Title != "Crit: acknowledged incident escalated" || events[0].Body != "Incident same" {
		t.Errorf("single lapse: %+v", events)
	}
}
