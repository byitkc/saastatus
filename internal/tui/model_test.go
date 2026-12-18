package tui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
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
	m := New(cfg, nil, nil, Marks{Stars: stars, Hidden: emptySet(t), Acks: emptyAcks(t)}, emptySettings(t), emptySnapshot(t))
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

	// Unfold, star the last operational page: it moves to the top and, with no page after it,
	// the selection stays put on the page before it.
	m = press(t, press(t, m, "c"), "G")
	if got := lines(m); got[len(got)-1] != ">Ops2" {
		t.Fatalf("bottom after unfolding: %q", got)
	}
	m = press(t, m, "s")
	if !stars.Has(statuses[0].ID) {
		t.Fatal("s did not star Ops2")
	}
	if got := lines(m); got[len(got)-1] != ">Ops1" {
		t.Fatalf("after starring the last page: %q", got)
	}
	m = press(t, press(t, m, "c"), "g") // fold again, select the starred page
	want = []string{
		"# STARRED 1", ">Ops2",
		"# CRITICAL 1", "Crit",
		"# DEGRADED 2", "Major", "Minor",
		"# INFO 1", "Maint",
		"# UNREACHABLE 1", "Down",
		"# OPERATIONAL 1",
	}
	if got := lines(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("starred and folded:\n got %q\nwant %q", got, want)
	}

	// Unstarring folds the page away; the selection moves on to the next page, not with it.
	m = press(t, m, "s")
	if got := lines(m); got[1] != ">Crit" || got[len(got)-1] != "# OPERATIONAL 2" {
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

func emptyAcks(t *testing.T) *state.Acks {
	t.Helper()
	a, err := state.LoadAcks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func emptyMarks(t *testing.T) Marks {
	return Marks{Stars: emptySet(t), Hidden: emptySet(t), Acks: emptyAcks(t)}
}

func emptySettings(t *testing.T) *state.Settings {
	t.Helper()
	s, err := state.LoadSettings(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func emptySnapshot(t *testing.T) *state.Snapshot {
	t.Helper()
	s, err := state.LoadSnapshot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapshotRestoresStatusesAndTiming(t *testing.T) {
	dir := t.TempDir()
	crit, ops := st("Crit", source.Critical, ""), st("Ops", source.None, "")
	cfg := config.Config{Interval: 5 * time.Minute, Sources: []source.Entry{crit.Entry, ops.Entry}}
	first := New(cfg, nil, nil, emptyMarks(t), emptySettings(t), func() *state.Snapshot {
		s, err := state.LoadSnapshot(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}())
	checked := time.Now().Add(-2 * time.Minute).Round(0)
	first.Update(polledMsg{statuses: []source.Status{crit, ops}, at: checked})

	relaunch := func(cfg config.Config) Model {
		t.Helper()
		s, err := state.LoadSnapshot(dir)
		if err != nil {
			t.Fatal(err)
		}
		return New(cfg, nil, nil, emptyMarks(t), emptySettings(t), s)
	}

	// Relaunched within the interval: the saved statuses show and the next check keeps its time.
	m := relaunch(cfg)
	if m.polling || !m.polled || !m.polledAt.Equal(checked) || !m.nextAt.Equal(checked.Add(5*time.Minute)) {
		t.Fatalf("relaunch: polling %v, polled %v, checked %s, next %s", m.polling, m.polled, m.polledAt, m.nextAt)
	}
	want := []string{"# CRITICAL 1", ">Crit", "# OPERATIONAL 1"}
	if got := lines(m); !reflect.DeepEqual(got, want) {
		t.Fatalf("restored list:\n got %q\nwant %q", got, want)
	}

	// Relaunched after the interval: the saved statuses show while checking now.
	cfg.Interval = time.Minute
	if m := relaunch(cfg); !m.polling || !m.polled || !reflect.DeepEqual(lines(m), want) {
		t.Fatalf("overdue relaunch: polling %v, polled %v, list %q", m.polling, m.polled, lines(m))
	}

	// A page added or reconfigured since has nothing saved: check now, keeping the others.
	cfg.Interval = 5 * time.Minute
	added := st("New", source.None, "")
	cfg.Sources = append(cfg.Sources, added.Entry)
	m = relaunch(cfg)
	if !m.polling || m.polled {
		t.Fatalf("relaunch with a new page: polling %v, polled %v", m.polling, m.polled)
	}
	if got := m.statuses[0]; got.ID != crit.ID || got.Indicator != source.Critical {
		t.Fatalf("saved page not restored beside the new one: %+v", got)
	}
	renamed := crit.Entry
	renamed.DisplayName = "Renamed"
	if m := relaunch(config.Config{Interval: 5 * time.Minute, Sources: []source.Entry{renamed, ops.Entry}}); !m.polling {
		t.Fatal("a renamed page kept its saved status")
	}
}

func TestIntervalKeys(t *testing.T) {
	dir := t.TempDir()
	settings, err := state.LoadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	ops := st("Ops", source.None, "")
	// The config's interval holds until +/- saves another.
	m := New(config.Config{Interval: 2 * time.Minute, Sources: []source.Entry{ops.Entry}}, nil, nil, emptyMarks(t), settings, emptySnapshot(t))
	at := time.Now()
	next, _ := m.Update(polledMsg{statuses: []source.Status{ops}, at: at})
	m = next.(Model)
	if m.cfg.Interval != 2*time.Minute {
		t.Fatalf("seeded interval = %s", m.cfg.Interval)
	}

	m = press(t, m, "+")
	if m.cfg.Interval != 150*time.Second || !m.nextAt.Equal(at.Add(150*time.Second)) || m.polling {
		t.Fatalf("after +: interval %s, next in %s, polling %v", m.cfg.Interval, m.nextAt.Sub(at), m.polling)
	}
	if reloaded, _ := state.LoadSettings(dir); reloaded.Interval != 150*time.Second {
		t.Fatalf("saved interval = %s", reloaded.Interval)
	}
	for range 30 {
		m = press(t, m, "+")
	}
	if m.cfg.Interval != config.MaxInterval {
		t.Fatalf("interval past the maximum: %s", m.cfg.Interval)
	}
	for range 30 {
		m = press(t, m, "-")
	}
	if m.cfg.Interval != config.MinInterval {
		t.Fatalf("interval past the minimum: %s", m.cfg.Interval)
	}

	// Shortening past what has elapsed since the last check checks now.
	m = press(t, press(t, m, "+"), "+") // 2m
	m.now = at.Add(100 * time.Second)
	if m.polling {
		t.Fatal("checking before the new interval is due")
	}
	m = press(t, m, "-") // 1m30s: overdue
	if !m.polling {
		t.Fatal("no check once the shorter interval was already due")
	}

	// A saved interval replaces the config's on the next run.
	if m := New(config.Config{Interval: 5 * time.Minute}, nil, nil, emptyMarks(t), settings, emptySnapshot(t)); m.cfg.Interval != 90*time.Second {
		t.Fatalf("restored interval = %s", m.cfg.Interval)
	}
}

func TestStarted(t *testing.T) {
	now := time.Date(2026, 12, 14, 8, 29, 0, 0, time.UTC)
	if got, want := started(now, now.Add(-17*time.Hour)), "started 2026-12-13 15:29 (17h ago)"; got != want {
		t.Errorf("started = %q, want %q", got, want)
	}
}

func TestWriteJSON(t *testing.T) {
	crit := st("Crit", source.Critical, "")
	startedAt := time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)
	crit.Incidents = []source.Incident{{ID: "a", Name: "A"}, {ID: "b", Name: "B", StartedAt: startedAt, UpdatedAt: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)}}
	crit.Components = []source.Component{{Name: "API", Status: "major_outage"}}
	ops, down, maint := st("Ops", source.None, ""), st("Down", source.Unknown, "HTTP 500"), st("Maint", source.Maintenance, "")
	stars, hidden := emptySet(t), emptySet(t)
	if err := stars.Toggle(ops.ID); err != nil {
		t.Fatal(err)
	}
	if err := hidden.Toggle(incidentKey(crit, crit.Incidents[0])); err != nil {
		t.Fatal(err)
	}

	var b strings.Builder
	at := time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)
	marks := Marks{Stars: stars, Hidden: hidden, Acks: emptyAcks(t)}
	if err := WriteJSON(&b, at, []source.Status{down, maint, crit, ops}, marks); err != nil {
		t.Fatal(err)
	}
	var got struct {
		CheckedAt *time.Time `json:"checked_at"`
		Summary   struct {
			Indicator   string
			Text        string
			Issues      int
			Unreachable int
		}
		Pages []struct {
			Name, Section, Indicator, Label, Error string
			Starred                                bool
			Components                             []struct{ Name, Status string }
			Incidents                              []struct {
				ID           string
				StartedAt    *time.Time `json:"started_at"`
				UpdatedAt    *time.Time `json:"updated_at"`
				Acknowledged bool
			}
			HiddenIncidents int `json:"hidden_incidents"`
		}
	}
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatalf("%v in\n%s", err, b.String())
	}
	if got.CheckedAt == nil || !got.CheckedAt.Equal(at) {
		t.Errorf("checked_at = %v", got.CheckedAt)
	}
	if s := got.Summary; s.Indicator != "critical" || s.Text != "2 issues" || s.Issues != 2 || s.Unreachable != 1 {
		t.Errorf("summary = %+v", s)
	}
	var order []string
	for _, p := range got.Pages {
		order = append(order, p.Name+" "+p.Section)
	}
	if want := []string{"Ops starred", "Crit critical", "Maint info", "Down unreachable"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("pages = %q, want %q", order, want)
	}
	if p := got.Pages[0]; !p.Starred || p.Indicator != "none" || p.Label != "Operational" || p.Incidents == nil || p.Components == nil {
		t.Errorf("starred page = %+v", p)
	}
	c := got.Pages[1]
	if c.HiddenIncidents != 1 || len(c.Incidents) != 1 || c.Incidents[0].ID != "b" || c.Incidents[0].UpdatedAt == nil {
		t.Errorf("incidents = %+v, hidden %d", c.Incidents, c.HiddenIncidents)
	}
	if s := c.Incidents[0].StartedAt; s == nil || !s.Equal(startedAt) {
		t.Errorf("started_at = %v, want %v", s, startedAt)
	}
	if len(c.Components) != 1 || c.Components[0].Status != "major_outage" {
		t.Errorf("components = %+v", c.Components)
	}
	if d := got.Pages[3]; d.Error != "HTTP 500" || d.Label != "Error" {
		t.Errorf("failed page = %+v", d)
	}

	// Acknowledging the last visible incident moves Crit to the acknowledged section.
	if err := marks.Acks.Change(map[string]state.Ack{incidentKey(crit, crit.Incidents[1]): ackOf(crit.Incidents[1])}, nil); err != nil {
		t.Fatal(err)
	}
	sectionOf := func(statuses ...source.Status) (string, bool) {
		t.Helper()
		b.Reset()
		if err := WriteJSON(&b, at, statuses, marks); err != nil {
			t.Fatal(err)
		}
		var out struct {
			Pages []struct {
				Section   string
				Incidents []struct{ Acknowledged bool }
			}
		}
		if err := json.Unmarshal([]byte(b.String()), &out); err != nil {
			t.Fatal(err)
		}
		p := out.Pages[0]
		return p.Section, p.Incidents[0].Acknowledged
	}
	if sec, acked := sectionOf(crit); sec != "acknowledged" || !acked {
		t.Errorf("acknowledged: section %q, incident acknowledged %v", sec, acked)
	}
	// An update since the acknowledgement ends it, though nothing has forgotten it yet.
	updated := crit
	updated.Incidents = []source.Incident{crit.Incidents[0], crit.Incidents[1]}
	updated.Incidents[1].UpdatedAt = updated.Incidents[1].UpdatedAt.Add(time.Minute)
	if sec, acked := sectionOf(updated); sec != "critical" || acked {
		t.Errorf("lapsed: section %q, incident acknowledged %v", sec, acked)
	}

	// Before any check: checked_at is null and every page is still checking.
	b.Reset()
	if err := WriteJSON(&b, time.Time{}, []source.Status{source.Pending(ops.Entry)}, emptyMarks(t)); err != nil {
		t.Fatal(err)
	}
	got.CheckedAt = &at
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got.CheckedAt != nil || got.Pages[0].Section != "checking" || got.Summary.Text != "Not checked yet" || got.Summary.Unreachable != 0 {
		t.Errorf("unchecked: checked_at %v, %+v, %+v", got.CheckedAt, got.Summary, got.Pages[0])
	}
}

func TestEvery(t *testing.T) {
	for d, want := range map[time.Duration]string{time.Minute: "1m", 150 * time.Second: "2m30s", 10 * time.Minute: "10m"} {
		if got := every(d); got != want {
			t.Errorf("every(%s) = %q, want %q", d, got, want)
		}
	}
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
	m := New(cfg, nil, nil, Marks{Stars: emptySet(t), Hidden: hidden, Acks: emptyAcks(t)}, emptySettings(t), emptySnapshot(t))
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
	m := New(config.Config{Sources: []source.Entry{crit.Entry}}, nil, nil, emptyMarks(t), emptySettings(t), emptySnapshot(t))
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

func TestFailedCheckKeepsLastReportAndUpcomingIsInfo(t *testing.T) {
	major, ops := st("Major", source.Major, ""), st("Ops", source.None, "")
	major.Incidents = []source.Incident{{ID: "1", Name: "API errors"}}
	ops.Upcoming = []source.Incident{{ID: "m", Name: "DB upgrade", StartedAt: time.Now().Add(3 * time.Hour)}}
	cfg := config.Config{Sources: []source.Entry{major.Entry, ops.Entry}}
	m := New(cfg, nil, nil, emptyMarks(t), emptySettings(t), emptySnapshot(t))
	next, _ := m.Update(polledMsg{statuses: []source.Status{major, ops}, at: time.Now()})
	m = next.(Model)

	failed := source.Pending(major.Entry)
	failed.Error = "HTTP 502"
	next, _ = m.Update(polledMsg{statuses: []source.Status{failed, ops}, at: time.Now()})
	m = next.(Model)
	if want := []string{"# DEGRADED 1", ">Major", "# INFO 1", "Ops"}; !reflect.DeepEqual(lines(m), want) {
		t.Fatalf("after a failed check:\n got %q\nwant %q", lines(m), want)
	}

	var b strings.Builder
	if err := WriteJSON(&b, time.Now(), m.statuses, m.Marks); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Pages []struct {
			Name, Section, Indicator, Error string
			Stale                           bool
			Incidents                       []struct{ Name string }
			Upcoming                        []struct{ Name string }
		}
	}
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatal(err)
	}
	p := got.Pages[0]
	if p.Name != "Major" || !p.Stale || p.Indicator != "major" || p.Error != "HTTP 502" || len(p.Incidents) != 1 {
		t.Errorf("stale page = %+v", p)
	}
	if u := got.Pages[1]; u.Section != "info" || u.Stale || len(u.Upcoming) != 1 || u.Upcoming[0].Name != "DB upgrade" {
		t.Errorf("page with upcoming maintenance = %+v", u)
	}

	for range source.MaxFailures - 1 {
		next, _ = m.Update(polledMsg{statuses: []source.Status{failed, ops}, at: time.Now()})
		m = next.(Model)
	}
	if want := []string{"# INFO 1", "Ops", "# UNREACHABLE 1", ">Major"}; !reflect.DeepEqual(lines(m), want) {
		t.Fatalf("after %d failed checks: %q", source.MaxFailures, lines(m))
	}
}
