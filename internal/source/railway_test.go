package source

import (
	"reflect"
	"testing"
)

func TestParseRailwayOperational(t *testing.T) {
	r, err := parseRailway([]byte(`{"entries": [], "activeIncidents": [], "maintenances": [
		{"slug": "later", "title": "Upcoming DB work", "status": "SCHEDULED", "components": []}]}`), "https://status.railway.com")
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "Railway" || r.Indicator != None || r.Description != "All Systems Operational" || len(r.Incidents) != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestParseRailwayIncidentsAndMaintenance(t *testing.T) {
	const base = "https://status.railway.com"
	r, err := parseRailway([]byte(`{
		"activeIncidents": [
			{"slug": "AB12", "title": " Elevated build failures ", "status": "IDENTIFIED",
			 "createdAt": "2026-12-06T21:58:24.247691+00:00",
			 "components": [
				{"name": "US East (Virginia, USA)", "groupName": "Builds & Deployments", "impact": "DEGRADED_PERFORMANCE"},
				{"name": "EU West (Amsterdam, Netherlands)", "groupName": "Builds & Deployments", "impact": "PARTIAL_OUTAGE"}],
			 "updates": [
				{"status": "IDENTIFIED", "createdAt": "2026-12-06T22:04:52.522319+00:00"},
				{"status": "INVESTIGATING", "createdAt": "2026-12-06T21:58:24.247691+00:00"}]},
			{"slug": "CD34", "title": "Looking into reports", "status": "TRIAGE", "components": [], "updates": []}
		],
		"maintenances": [
			{"slug": "m1", "title": "Postgres upgrade", "status": "IN_PROGRESS", "scheduledStart": "2026-12-07T01:00:00Z",
			 "components": [{"component": {"name": "US East (Virginia, USA)", "groupName": "Builds & Deployments"}}], "updates": []},
			{"slug": "m2", "title": "Next week", "status": "SCHEDULED", "scheduledStart": "2026-12-14T01:00:00Z", "components": [], "updates": []}
		]
	}`), base)
	if err != nil {
		t.Fatal(err)
	}
	// Partial outage is the worst impact: major, worded as the page words it.
	if r.Indicator != Major || r.Description != "Partial Outage" {
		t.Errorf("indicator %q, description %q", r.Indicator, r.Description)
	}
	// Each component once, at its worst impact: maintenance doesn't mask the degradation.
	wantComponents := []Component{
		{"Builds & Deployments / US East (Virginia, USA)", "degraded_performance"},
		{"Builds & Deployments / EU West (Amsterdam, Netherlands)", "partial_outage"},
	}
	if !reflect.DeepEqual(r.Components, wantComponents) {
		t.Errorf("components = %+v", r.Components)
	}
	want := []Incident{
		{
			ID: "incident/AB12", Name: "Elevated build failures", Status: "identified", Impact: "major", URL: base + "/incident/AB12",
			UpdatedAt:  mustTime(t, "2026-12-06T22:04:52.522319+00:00"),
			StartedAt:  mustTime(t, "2026-12-06T21:58:24.247691+00:00"),
			Components: []string{"Builds & Deployments / US East (Virginia, USA)", "Builds & Deployments / EU West (Amsterdam, Netherlands)"},
		},
		{ID: "incident/CD34", Name: "Looking into reports", Status: "triage", Impact: "minor", URL: base + "/incident/CD34"},
		{
			ID: "maintenance/m1", Name: "Postgres upgrade", Status: "in_progress", Impact: "maintenance", URL: base + "/maintenance/m1",
			UpdatedAt: mustTime(t, "2026-12-07T01:00:00Z"), StartedAt: mustTime(t, "2026-12-07T01:00:00Z"),
			Components: []string{"Builds & Deployments / US East (Virginia, USA)"},
		},
	}
	if !reflect.DeepEqual(r.Incidents, want) {
		t.Errorf("incidents:\n got %+v\nwant %+v", r.Incidents, want)
	}
	wantUpcoming := []Incident{{
		ID: "maintenance/m2", Name: "Next week", Status: "scheduled", Impact: "maintenance", URL: base + "/maintenance/m2",
		StartedAt: mustTime(t, "2026-12-14T01:00:00Z"),
	}}
	if !reflect.DeepEqual(r.Upcoming, wantUpcoming) {
		t.Errorf("upcoming:\n got %+v\nwant %+v", r.Upcoming, wantUpcoming)
	}
}

func TestParseRailwayMaintenanceOnly(t *testing.T) {
	r, err := parseRailway([]byte(`{"activeIncidents": [], "maintenances": [
		{"slug": "m1", "title": "Upgrade", "status": "IN_PROGRESS", "components": []}]}`), "https://status.railway.com")
	if err != nil || r.Indicator != Maintenance || r.Description != "Under Maintenance" {
		t.Fatalf("got %+v, %v", r, err)
	}
}
