package notify

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/source"
)

func status(id string, ind source.Indicator, desc string, incidents ...string) source.Status {
	s := source.Status{Entry: source.Entry{ID: id}, Report: source.Report{Name: "Example " + id, Indicator: ind, Description: desc}}
	for _, name := range incidents {
		s.Incidents = append(s.Incidents, source.Incident{ID: name, Name: name})
	}
	return s
}

func TestDiffDegradeRepeatRecover(t *testing.T) {
	state, events := diff(nil, []source.Status{status("a", source.None, "All Systems Operational")})
	if len(events) != 0 {
		t.Fatalf("operational first check raised %+v", events)
	}

	degraded := status("a", source.Minor, "Partially Degraded Service", "API errors", "Webhooks delayed")
	state, events = diff(state, []source.Status{degraded})
	want := []Event{{Page: "a", Title: "Example a: Partially Degraded Service", Body: "API errors; Webhooks delayed"}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("degrade events = %+v", events)
	}

	if state, events = diff(state, []source.Status{degraded}); len(events) != 0 {
		t.Fatalf("repeat raised %+v", events)
	}

	_, events = diff(state, []source.Status{status("a", source.None, "")})
	want = []Event{{Page: "a", Title: "Example a: recovered", Body: "All Systems Operational", Recovered: true}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("recovery events = %+v", events)
	}
}

func TestDiffFailedCheckKeepsStateAndDropsRemoved(t *testing.T) {
	prev := map[string]pageState{"a": {Indicator: source.Major, Incidents: []string{}}, "gone": {Indicator: source.Minor}}
	failed := status("a", source.Unknown, "")
	failed.Error = "HTTP 500"
	next, events := diff(prev, []source.Status{failed})
	if len(events) != 0 {
		t.Errorf("failed check raised %+v", events)
	}
	if want := map[string]pageState{"a": prev["a"]}; !reflect.DeepEqual(next, want) {
		t.Errorf("next = %+v", next)
	}
}

func TestMergeSkipsPagesAlreadyNotified(t *testing.T) {
	changed := []Event{{Page: "a", Title: "A: major"}}
	extra := []Event{{Page: "a", Title: "A: acknowledged incident escalated"}, {Page: "b", Title: "B: acknowledged incident updated"}}
	want := []Event{changed[0], extra[1]}
	if got := merge(changed, extra); !reflect.DeepEqual(got, want) {
		t.Errorf("merge = %+v", got)
	}
}

func TestDiffNamesComponentsWithoutIncidents(t *testing.T) {
	s := status("a", source.Major, "")
	for _, n := range []string{"Git", "API", "Pages", "Actions"} {
		s.Components = append(s.Components, source.Component{Name: n})
	}
	_, events := diff(nil, []source.Status{s})
	want := []Event{{Page: "a", Title: "Example a: major", Body: "Git, API, Pages"}}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events = %+v", events)
	}
}

func TestDiffNewIncidentOnDegradedPage(t *testing.T) {
	state, _ := diff(nil, []source.Status{status("a", source.Minor, "Minor", "API errors")})

	// Same indicator, one more incident: only the new one is named.
	state, events := diff(state, []source.Status{status("a", source.Minor, "Minor", "API errors", "Webhooks delayed")})
	want := []Event{{Page: "a", Title: "Example a: new incident", Body: "Webhooks delayed"}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("new incident events = %+v", events)
	}

	// A failed check, stale or not, raises nothing and forgets nothing.
	stale := status("a", source.Minor, "Minor", "API errors")
	stale.Error = "HTTP 502"
	if state, events = diff(state, []source.Status{stale}); len(events) != 0 {
		t.Fatalf("stale check raised %+v", events)
	}
	if _, events = diff(state, []source.Status{status("a", source.Minor, "Minor", "API errors", "Webhooks delayed")}); len(events) != 0 {
		t.Fatalf("incidents seen before the failed check raised %+v", events)
	}

	// An incident that clears and another that opens at once still notifies.
	_, events = diff(state, []source.Status{status("a", source.Minor, "Minor", "Git slow", "Pages down", "Actions queued")})
	want = []Event{{Page: "a", Title: "Example a: 3 new incidents", Body: "Git slow; Pages down; Actions queued"}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("several new incidents = %+v", events)
	}
}

func TestObserveReadsOldStateWithoutRenotifying(t *testing.T) {
	dir := t.TempDir()
	// Older versions saved only the indicator.
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"a":"minor"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := New(config.Notifications{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	prev, err := n.load()
	if err != nil {
		t.Fatal(err)
	}
	next, events := diff(prev, []source.Status{status("a", source.Minor, "Minor", "API errors")})
	if len(events) != 0 {
		t.Fatalf("incidents open before the upgrade raised %+v", events)
	}
	if err := n.save(next); err != nil {
		t.Fatal(err)
	}
	if reloaded, err := n.load(); err != nil || !reflect.DeepEqual(reloaded, next) {
		t.Fatalf("reloaded %+v, %v; want %+v", reloaded, err, next)
	}
}
