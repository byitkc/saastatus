package source

import (
	"reflect"
	"testing"
)

func TestFilterShows(t *testing.T) {
	f, err := NewFilter([]string{"Cloudflare Sites and Services", "north america", "Automate*"})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"Cloudflare Sites and Services / Workers": true,  // by group
		"North America / Ashburn, VA - (IAD)":     true,  // by group, ignoring case
		"Automate (EMEA)":                         true,  // glob on an ungrouped name
		"Europe / Athens, Greece - (ATH)":         false, // other region
		"North America Extra / X":                 false, // group must match whole
		"Workers":                                 false,
	} {
		if got := f.Shows(name); got != want {
			t.Errorf("Shows(%q) = %v, want %v", name, got, want)
		}
	}
	if _, err := NewFilter([]string{"ok", " "}); err == nil {
		t.Error("an empty pattern should be an error")
	}
	if f, err := NewFilter(nil); f != nil || err != nil || !f.Shows("anything") {
		t.Errorf("no patterns: %v, %v", f, err)
	}
}

func TestFilterApply(t *testing.T) {
	f, _ := NewFilter([]string{"Global", "North America"})
	regional := Incident{Name: "AMS reroute", Components: []string{"Europe / Amsterdam"}}
	mixed := Incident{Name: "Workers", Components: []string{"Europe / Paris", "Global / Workers"}}
	unscoped := Incident{Name: "Unscoped"}
	report := Report{
		Indicator:   Minor,
		Description: "Partially Degraded Service",
		Components: []Component{
			{"Europe / Amsterdam", "partial_outage"},
			{"North America / Dallas", "under_maintenance"},
			{"Asia / Tokyo", "partial_outage"},
		},
		Incidents: []Incident{regional, mixed, unscoped},
	}
	got := f.Apply(report)
	if want := []Component{{"North America / Dallas", "under_maintenance"}}; !reflect.DeepEqual(got.Components, want) {
		t.Errorf("components = %+v", got.Components)
	}
	if want := []Incident{mixed, unscoped}; !reflect.DeepEqual(got.Incidents, want) {
		t.Errorf("incidents = %+v", got.Incidents)
	}
	if got.Hidden != 3 || got.Indicator != Minor || got.Description != "Partially Degraded Service" {
		t.Errorf("something still shown keeps the page's status: %+v", got)
	}

	// Trouble only outside the watched components: the page is operational.
	report.Components, report.Incidents = report.Components[:1], []Incident{regional}
	got = f.Apply(report)
	if got.Indicator != None || got.Hidden != 2 || len(got.Components)+len(got.Incidents) != 0 {
		t.Errorf("all hidden: %+v", got)
	}
	// A page degraded without naming anything keeps its status: nothing was hidden.
	if got := f.Apply(Report{Indicator: Minor}); got.Indicator != Minor {
		t.Errorf("nothing hidden: %+v", got)
	}
}
