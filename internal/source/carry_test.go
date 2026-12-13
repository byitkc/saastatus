package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCarryKeepsLastGoodReportUntilMaxFailures(t *testing.T) {
	read := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	good := Status{Entry: Entry{ID: "a"}, Report: Report{Name: "A", Indicator: Major, Incidents: []Incident{{ID: "1"}}}, ReadAt: read}
	fail := Status{Entry: Entry{ID: "a"}, Report: Report{Name: "a.test", Indicator: Unknown}, Error: "HTTP 502"}

	cur := []Status{good}
	for n := 1; n < MaxFailures; n++ {
		cur = Carry(cur, []Status{fail})
		if s := cur[0]; !s.Stale() || s.Failures != n || s.Indicator != Major || len(s.Incidents) != 1 || !s.ReadAt.Equal(read) || s.Error != "HTTP 502" {
			t.Fatalf("failure %d: %+v", n, s)
		}
	}
	cur = Carry(cur, []Status{fail})
	if s := cur[0]; s.Stale() || s.Indicator != Unknown || s.Failures != MaxFailures {
		t.Fatalf("failure %d should be unreachable: %+v", MaxFailures, s)
	}
	if cur = Carry(cur, []Status{good}); cur[0].Failures != 0 || cur[0].Error != "" {
		t.Fatalf("recovery: %+v", cur[0])
	}

	// Nothing good to carry: unreachable at once.
	pending := Pending(Entry{ID: "a", URL: "https://a.test"})
	if s := Carry([]Status{pending}, []Status{fail})[0]; s.Stale() || s.Failures != 1 {
		t.Fatalf("first check failing: %+v", s)
	}
}

func TestCheckRetriesServerErrorsOnce(t *testing.T) {
	defer func(d time.Duration) { retryDelay = d }(retryDelay)
	retryDelay = time.Millisecond
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/flaky"+summaryPath && calls.Add(1) == 1:
			http.Error(w, "busy", http.StatusBadGateway)
		case r.URL.Path == "/flaky"+summaryPath:
			w.Write([]byte(`{"page": {"name": "Flaky"}, "status": {"indicator": "none"}}`))
		case r.URL.Path == "/missing"+summaryPath:
			calls.Add(100)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewChecker(srv.Client(), time.Second, 0)

	got := c.CheckAll(context.Background(), []Entry{{ID: "a", Kind: "statuspage", URL: srv.URL + "/flaky"}})
	if got[0].Error != "" || got[0].Name != "Flaky" || calls.Load() != 2 {
		t.Fatalf("flaky: %+v after %d calls", got[0], calls.Load())
	}
	got = c.CheckAll(context.Background(), []Entry{{ID: "b", Kind: "statuspage", URL: srv.URL + "/missing"}})
	if got[0].Error != "HTTP 404" || calls.Load() != 102 {
		t.Fatalf("a 404 is not retried: %+v after %d calls", got[0], calls.Load())
	}
}

func TestWithinLookahead(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	upcoming := []Incident{
		{ID: "soon", StartedAt: at(2), EndsAt: at(4)},
		{ID: "late-start", StartedAt: at(-1), EndsAt: at(1)}, // listed as upcoming but under way
		{ID: "over", StartedAt: at(-3), EndsAt: at(-1)},
		{ID: "far", StartedAt: at(30)},
		{ID: "unplaced"},
	}
	var ids []string
	for _, m := range within(upcoming, now, 24*time.Hour) {
		ids = append(ids, m.ID)
	}
	if want := "soon late-start"; joinIDs(ids) != want {
		t.Errorf("within 24h = %q, want %q", joinIDs(ids), want)
	}
	if got := within(upcoming, now, 0); len(got) != 0 {
		t.Errorf("a 0 lookahead kept %+v", got)
	}
}

func joinIDs(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += " "
		}
		out += id
	}
	return out
}
