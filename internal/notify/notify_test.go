package notify

import (
	"reflect"
	"testing"

	"github.com/byitkc/saastatus/internal/source"
)

func status(id string, ind source.Indicator, desc string, incidents ...string) source.Status {
	s := source.Status{Entry: source.Entry{ID: id}, Report: source.Report{Name: "Example " + id, Indicator: ind, Description: desc}}
	for _, name := range incidents {
		s.Incidents = append(s.Incidents, source.Incident{Name: name})
	}
	return s
}

func TestDiffDegradeRepeatRecover(t *testing.T) {
	state, events := Diff(nil, []source.Status{status("a", source.None, "All Systems Operational")})
	if len(events) != 0 {
		t.Fatalf("operational first check raised %+v", events)
	}

	degraded := status("a", source.Minor, "Partially Degraded Service", "API errors", "Webhooks delayed")
	state, events = Diff(state, []source.Status{degraded})
	want := []Event{{Title: "Example a: Partially Degraded Service", Body: "API errors; Webhooks delayed"}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("degrade events = %+v", events)
	}

	if state, events = Diff(state, []source.Status{degraded}); len(events) != 0 {
		t.Fatalf("repeat raised %+v", events)
	}

	_, events = Diff(state, []source.Status{status("a", source.None, "")})
	want = []Event{{Title: "Example a: recovered", Body: "All Systems Operational", Recovered: true}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("recovery events = %+v", events)
	}
}

func TestDiffFailedCheckKeepsStateAndDropsRemoved(t *testing.T) {
	prev := map[string]source.Indicator{"a": source.Major, "gone": source.Minor}
	failed := status("a", source.Unknown, "")
	failed.Error = "HTTP 500"
	next, events := Diff(prev, []source.Status{failed})
	if len(events) != 0 {
		t.Errorf("failed check raised %+v", events)
	}
	if want := map[string]source.Indicator{"a": source.Major}; !reflect.DeepEqual(next, want) {
		t.Errorf("next = %+v", next)
	}
}

func TestDiffNamesComponentsWithoutIncidents(t *testing.T) {
	s := status("a", source.Major, "")
	for _, n := range []string{"Git", "API", "Pages", "Actions"} {
		s.Components = append(s.Components, source.Component{Name: n})
	}
	_, events := Diff(nil, []source.Status{s})
	want := []Event{{Title: "Example a: major", Body: "Git, API, Pages"}}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events = %+v", events)
	}
}
