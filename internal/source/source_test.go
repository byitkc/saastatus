package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestParseSummaryOperational(t *testing.T) {
	r, err := parseSummary([]byte(`{
		"page": {"name": "GitHub", "url": "https://www.githubstatus.com"},
		"status": {"indicator": "none", "description": "All Systems Operational"},
		"components": [{"name": "Git Operations", "status": "operational", "group": false}],
		"incidents": [], "scheduled_maintenances": []
	}`), "https://www.githubstatus.com")
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "GitHub" || r.Indicator != None || len(r.Components) != 0 || len(r.Incidents) != 0 {
		t.Fatalf("got %+v", r)
	}
}

func TestParseSummaryAffected(t *testing.T) {
	r, err := parseSummary([]byte(`{
		"page": {"name": "Cloudflare", "url": "https://www.cloudflarestatus.com"},
		"status": {"indicator": "minor", "description": "Minor Service Outage"},
		"components": [
			{"id": "g1", "name": "Datto EDR", "status": "partial_outage", "group": true},
			{"id": "g2", "name": "Partner Portal", "status": "operational", "group": true},
			{"id": "c1", "name": "AMS", "status": "operational", "group": false, "group_id": "g1"},
			{"id": "c2", "name": "Login", "status": "partial_outage", "group": false, "group_id": "g1"},
			{"id": "c3", "name": "Login", "status": "major_outage", "group": false, "group_id": "g2"},
			{"id": "c4", "name": "Workers", "status": "degraded_performance", "group": null, "group_id": null}
		],
		"incidents": [{"id": "inc1", "name": "SSL Delays", "status": "identified", "impact": "minor",
			"shortlink": "https://stspg.io/abc", "updated_at": "2026-12-10T12:00:00.123Z", "started_at": "2026-12-10T11:00:00Z",
			"incident_updates": [{"body": " Fix is rolling out. "}, {"body": "Investigating."}],
			"components": [{"name": "Login", "group_id": "g2"}, {"name": "Workers", "group_id": null}]}],
		"scheduled_maintenances": [
			{"name": "DFW maintenance", "status": "in_progress", "impact": "maintenance", "updated_at": ""},
			{"name": "SIN maintenance", "status": "scheduled", "impact": "maintenance", "updated_at": "",
				"scheduled_for": "2026-12-14T07:00:00Z", "scheduled_until": "2026-12-14T11:00:00Z"}
		]
	}`), "https://www.cloudflarestatus.com")
	if err != nil {
		t.Fatal(err)
	}
	want := []Component{
		{"Datto EDR / Login", "partial_outage"},
		{"Partner Portal / Login", "major_outage"},
		{"Workers", "degraded_performance"},
	}
	if !reflect.DeepEqual(r.Components, want) {
		t.Errorf("components = %+v", r.Components)
	}
	if len(r.Incidents) != 2 {
		t.Fatalf("incidents = %+v", r.Incidents)
	}
	if got := r.Incidents[0]; got.ID != "inc1" || got.URL != "https://stspg.io/abc" || !got.UpdatedAt.Equal(mustTime(t, "2026-12-10T12:00:00.123Z")) ||
		!reflect.DeepEqual(got.Components, []string{"Partner Portal / Login", "Workers"}) ||
		!got.StartedAt.Equal(mustTime(t, "2026-12-10T11:00:00Z")) || got.Update != "Fix is rolling out." {
		t.Errorf("incident = %+v", got)
	}
	if len(r.Upcoming) != 1 || r.Upcoming[0].Name != "SIN maintenance" ||
		!r.Upcoming[0].StartedAt.Equal(mustTime(t, "2026-12-14T07:00:00Z")) || !r.Upcoming[0].EndsAt.Equal(mustTime(t, "2026-12-14T11:00:00Z")) {
		t.Errorf("upcoming = %+v", r.Upcoming)
	}
	if got := r.Incidents[1]; got.Name != "DFW maintenance" || got.URL != "https://www.cloudflarestatus.com" || !got.UpdatedAt.IsZero() {
		t.Errorf("maintenance = %+v", got)
	}
}

func TestParseSummaryUnknownIndicatorAndNoName(t *testing.T) {
	r, err := parseSummary([]byte(`{"status": {"indicator": "weird"}}`), "https://status.example.test")
	if err != nil {
		t.Fatal(err)
	}
	if r.Indicator != Minor || r.Name != "status.example.test" || r.PageURL != "https://status.example.test" {
		t.Fatalf("got %+v", r)
	}
}

const statusioID = "619cf82551fec9053d612f09"

func statusioHTML(title string) string {
	return `<html><head><title>` + title + `</title></head><body><script>
		var config = { statuspage_id: "` + statusioID + `", other: 1 }
	</script></body></html>`
}

// TestParseSummaryStartTimes reads incidents' started_at, else created_at, and maintenances'
// scheduled_for, else started_at.
func TestParseSummaryStartTimes(t *testing.T) {
	r, err := parseSummary([]byte(`{"status": {"indicator": "minor"},
		"incidents": [
			{"id": "a", "started_at": "2026-12-10T09:00:00Z", "created_at": "2026-12-10T09:05:00Z"},
			{"id": "b", "started_at": null, "created_at": "2026-12-10T09:05:00Z"}],
		"scheduled_maintenances": [
			{"id": "m", "status": "in_progress", "scheduled_for": "2026-12-10T06:00:00Z", "started_at": "2026-12-10T05:00:00Z"},
			{"id": "n", "status": "in_progress", "scheduled_for": null, "started_at": "2026-12-10T05:00:00Z"}]
	}`), "https://x.test")
	if err != nil {
		t.Fatal(err)
	}
	var got []time.Time
	for _, i := range r.Incidents {
		got = append(got, i.StartedAt)
	}
	want := []time.Time{
		mustTime(t, "2026-12-10T09:00:00Z"), mustTime(t, "2026-12-10T09:05:00Z"),
		mustTime(t, "2026-12-10T06:00:00Z"), mustTime(t, "2026-12-10T05:00:00Z"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("started = %v, want %v", got, want)
	}
}

func TestPageFromHTML(t *testing.T) {
	p, err := pageFromHTML(statusioHTML(" Product &amp; Services Status "), "https://status.example.test")
	if err != nil || p != (statusioPage{ID: statusioID, Name: "Product & Services Status"}) {
		t.Fatalf("got %+v, %v", p, err)
	}
	if p, _ := pageFromHTML(statusioHTML(""), "https://status.example.test"); p.Name != "status.example.test" {
		t.Errorf("untitled name = %q", p.Name)
	}
	if _, err := pageFromHTML("<html><title>Plain</title></html>", "https://x.test"); err == nil || !strings.Contains(err.Error(), "page id") {
		t.Errorf("err = %v", err)
	}
}

func TestParseStatusio(t *testing.T) {
	const base = "https://status.example.test"
	r, err := parseStatus([]byte(`{"result": {
		"status_overall": {"status": "Service Disruption", "status_code": 500},
		"status": [
			{"name": "CW Platform", "status": "Operational", "status_code": 100,
			 "containers": [{"name": "EMEA", "status": "Operational", "status_code": 100}]},
			{"name": "Automate", "status": "Service Disruption", "status_code": 500, "containers": [
				{"name": "EMEA", "status": "Operational", "status_code": 100},
				{"name": "All Regions", "status": "Service Disruption", "status_code": 500}]},
			{"name": "Docs", "status": "Degraded Performance", "status_code": 300, "containers": []}
		],
		"incidents": [
			{"_id": "abc", "name": "Automate availability ", "current_active": true,
			 "datetime_open": "2026-12-10T10:00:00Z", "messages": [
				{"state": 100, "status": 400, "datetime": "2026-12-10T10:00:00Z"},
				{"state": 200, "status": 500, "datetime": "2026-12-10T12:00:00Z", "details": "Cause found. "}]},
			{"_id": "old", "name": "Resolved last week", "current_active": false, "messages": []},
			{"_id": "stale", "name": "Resolved but still active", "current_active": true, "messages": [
				{"state": 400, "status": 100, "datetime": "2026-03-03T08:54:00Z"}]}
		],
		"maintenance": {
			"active": [{"_id": "m1", "name": "Database upgrade", "messages": [],
			 "datetime_planned_start": "2026-12-10T06:00:00Z", "datetime_open": "2026-12-09T18:00:00Z"}],
			"upcoming": [{"_id": "m2", "name": "Later", "messages": [],
				"datetime_planned_start": "2026-12-14T05:30:00Z", "datetime_planned_end": "2026-12-14T06:30:00Z"}]
		}
	}}`), base, statusioPage{ID: statusioID, Name: "Example Status"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "Example Status" || r.Indicator != Critical || r.Description != "Service Disruption" {
		t.Errorf("got %+v", r)
	}
	wantComponents := []Component{{"Automate (All Regions)", "Service Disruption"}, {"Docs", "Degraded Performance"}}
	if !reflect.DeepEqual(r.Components, wantComponents) {
		t.Errorf("components = %+v", r.Components)
	}
	wantIncidents := []Incident{
		{
			ID: "abc", Name: "Automate availability", Status: "identified", Impact: "critical",
			URL:       base + "/pages/incident/" + statusioID + "/abc",
			StartedAt: mustTime(t, "2026-12-10T10:00:00Z"), UpdatedAt: mustTime(t, "2026-12-10T12:00:00Z"),
			Update: "Cause found.",
		},
		{
			ID: "m1", Name: "Database upgrade", Status: "in_progress", Impact: "maintenance", URL: base,
			StartedAt: mustTime(t, "2026-12-10T06:00:00Z"), UpdatedAt: mustTime(t, "2026-12-09T18:00:00Z"),
		},
	}
	if !reflect.DeepEqual(r.Incidents, wantIncidents) {
		t.Errorf("incidents = %+v", r.Incidents)
	}
	wantUpcoming := []Incident{{
		ID: "m2", Name: "Later", Status: "scheduled", Impact: "maintenance", URL: base,
		StartedAt: mustTime(t, "2026-12-14T05:30:00Z"), EndsAt: mustTime(t, "2026-12-14T06:30:00Z"),
	}}
	if !reflect.DeepEqual(r.Upcoming, wantUpcoming) {
		t.Errorf("upcoming = %+v", r.Upcoming)
	}
}

func TestStatusioCodes(t *testing.T) {
	for code, want := range map[string]Indicator{
		"100": None, "200": Maintenance, "300": Minor, "400": Major,
		"500": Critical, "600": Critical, "999": Minor, "null": Minor,
	} {
		r, err := parseStatus([]byte(`{"result": {"status_overall": {"status_code": `+code+`}}}`), "https://x.test", statusioPage{})
		if err != nil || r.Indicator != want {
			t.Errorf("code %s: got %q, %v; want %q", code, r.Indicator, err, want)
		}
	}
}

// TestStatusioCheckCachesPage reads the hosted page once, then only the API.
func TestStatusioCheckCachesPage(t *testing.T) {
	var fetched []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched = append(fetched, r.URL.Path)
		if r.URL.Path == "/" {
			w.Write([]byte(statusioHTML("Cached Status")))
			return
		}
		w.Write([]byte(`{"result": {"status_overall": {"status_code": 100}}}`))
	}))
	defer srv.Close()
	s := &statusio{client: srv.Client(), api: srv.URL + "/api/", pages: map[string]statusioPage{}}
	for range 2 {
		r, err := s.Check(context.Background(), srv.URL)
		if err != nil || r.Name != "Cached Status" || r.Indicator != None {
			t.Fatalf("got %+v, %v", r, err)
		}
	}
	if want := []string{"/", "/api/" + statusioID, "/api/" + statusioID}; !reflect.DeepEqual(fetched, want) {
		t.Errorf("fetched %v, want %v", fetched, want)
	}
}

func TestCardFor(t *testing.T) {
	for raw, want := range map[string]string{
		"https://status.cloud.microsoft":       "Microsoft 365",
		"https://status.cloud.microsoft/M365/": "Microsoft 365",
		"https://status.cloud.microsoft/azure": "Microsoft Azure",
	} {
		if card, err := cardFor(raw); err != nil || card.Name != want {
			t.Errorf("%s: got %+v, %v", raw, card, err)
		}
	}
	if _, err := cardFor("https://status.cloud.microsoft/xbox"); err == nil || !strings.Contains(err.Error(), `"xbox"`) {
		t.Errorf("xbox err = %v", err)
	}
}

func TestParsePost(t *testing.T) {
	m365 := msCards["m365"]
	r, err := parsePost([]byte(`{"Status": "Available", "Title": ""}`), m365)
	if err != nil || r.Indicator != None || r.Description != "Available" || len(r.Incidents) != 0 {
		t.Errorf("available: %+v, %v", r, err)
	}
	r, err = parsePost([]byte(`{"Status": "Service degradation",
		"Title": " Users may be unable to access Exchange Online ",
		"AuthoredDateTime": "2026-12-10T16:05:00+00:00",
		"LastUpdatedTime": "2026-12-10T17:22:00.828136+00:00"}`), m365)
	want := []Incident{{
		ID: "Users may be unable to access Exchange Online", Name: "Users may be unable to access Exchange Online", Status: "Service degradation",
		Impact: "major", URL: "https://status.cloud.microsoft", StartedAt: mustTime(t, "2026-12-10T16:05:00+00:00"),
		UpdatedAt: mustTime(t, "2026-12-10T17:22:00.828136+00:00"),
	}}
	if err != nil || r.Indicator != Major || !reflect.DeepEqual(r.Incidents, want) {
		t.Errorf("degraded: %+v, %v", r, err)
	}
	if r, _ := parsePost([]byte(`{"Status": "Service degradation", "Title": null}`), m365); r.Incidents[0].Name != "Microsoft 365: Service degradation" {
		t.Errorf("untitled = %q", r.Incidents[0].Name)
	}
	if r, _ := parsePost([]byte(`{"Status": "Service restored"}`), m365); r.Indicator != None {
		t.Errorf("restored = %q", r.Indicator)
	}
	if r, _ := parsePost([]byte(`{"Status": "Something new"}`), m365); r.Indicator != Minor {
		t.Errorf("new status = %q", r.Indicator)
	}
	if _, err := parsePost([]byte(`{"Status": "Unknown"}`), m365); err == nil {
		t.Error("Unknown status should fail the check")
	}
}

func TestMicrosoftCheckFetchesCard(t *testing.T) {
	var fetched []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched = append(fetched, r.URL.Path)
		w.Write([]byte(`{"Status": "Available"}`))
	}))
	defer srv.Close()
	m := microsoft{client: srv.Client()}
	for _, path := range []string{"", "/azure"} {
		if _, err := m.Check(context.Background(), srv.URL+path); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"/api/posts/mac", "/api/posts/azure"}; !reflect.DeepEqual(fetched, want) {
		t.Errorf("fetched %v, want %v", fetched, want)
	}
}

func TestDetect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sp" + summaryPath:
			w.Write([]byte(`{"page": {"name": "Example"}, "status": {"indicator": "none"}}`))
		case "/sio":
			w.Write([]byte(`<title>Example</title><script>statuspage_id: "0123456789abcdef01234567"</script>`))
		case "/api/posts/azure":
			w.Write([]byte(`{"Status": "Available"}`))
		case "/rw/api/status":
			w.Write([]byte(`{"activeIncidents": [], "maintenances": []}`))
		case "/json/api/status", "/json" + summaryPath:
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewChecker(srv.Client(), time.Second, 0)
	for path, want := range map[string]string{
		"/sp": "statuspage", "/sp" + summaryPath: "statuspage", "/sio": "statusio", "/azure": "microsoft", "/rw": "railway",
	} {
		if got, err := c.Detect(context.Background(), srv.URL+path); got != want || err != nil {
			t.Errorf("%s: got %q, %v; want %q", path, got, err, want)
		}
	}
	// Any JSON at a format's API path isn't enough.
	_, err := c.Detect(context.Background(), srv.URL+"/json")
	want := `no supported status page found (aws: HTTP 404; microsoft: Unknown Microsoft service "json" (use /m365 or /azure); ` +
		`railway: Not a Railway status API; statusio: HTTP 404; statuspage: Not a Statuspage summary.json)`
	if err == nil || err.Error() != want {
		t.Errorf("json: err = %v", err)
	}
}

func TestCheckAll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok" + summaryPath:
			w.Write([]byte(`{"page": {"name": "Example"}, "status": {"indicator": "none"}}`))
		case "/slow" + summaryPath:
			<-r.Context().Done()
		default:
			http.Error(w, "nope", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	c := NewChecker(srv.Client(), 200*time.Millisecond, 0)
	entries := []Entry{
		{ID: "a", Kind: "statuspage", URL: srv.URL + "/ok", DisplayName: "Renamed"},
		{ID: "b", Kind: "statuspage", URL: srv.URL + "/broken"},
		{ID: "c", Kind: "rss", URL: "https://feed.example.test/rss"},
		{ID: "d", Kind: "statuspage", URL: srv.URL + "/slow"},
	}
	got := c.CheckAll(context.Background(), entries)
	if got[0].Name != "Renamed" || got[0].Indicator != None || got[0].Error != "" {
		t.Errorf("ok: %+v", got[0])
	}
	if got[1].Error != "HTTP 500" || got[1].Indicator != Unknown || got[1].Name != "127.0.0.1" {
		t.Errorf("broken: %+v", got[1])
	}
	if got[2].Error != `Unsupported source kind "rss"` || got[2].Name != "feed.example.test" {
		t.Errorf("rss: %+v", got[2])
	}
	if got[3].Error != "Timed out after 200ms" {
		t.Errorf("slow: %+v", got[3])
	}
}
