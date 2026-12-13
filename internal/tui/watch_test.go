package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
)

func TestExitCode(t *testing.T) {
	at := time.Now()
	stale := st("Stale", source.Major, "HTTP 502")
	for _, c := range []struct {
		name     string
		at       time.Time
		statuses []source.Status
		want     int
	}{
		{"never checked", time.Time{}, nil, ExitUnknown},
		{"all fine", at, []source.Status{st("A", source.None, ""), st("M", source.Maintenance, "")}, ExitOK},
		{"minor beats unreachable", at, []source.Status{st("D", source.Unknown, "HTTP 500"), st("B", source.Minor, "")}, ExitWarning},
		{"unreachable", at, []source.Status{st("A", source.None, ""), st("D", source.Unknown, "HTTP 500")}, ExitUnknown},
		{"stale counts its last status", at, []source.Status{st("B", source.Minor, ""), stale}, ExitCritical},
		{"critical", at, []source.Status{st("C", source.Critical, "")}, ExitCritical},
	} {
		if got := ExitCode(c.at, c.statuses); got != c.want {
			t.Errorf("%s: ExitCode = %d, want %d", c.name, got, c.want)
		}
	}
}

// syncWriter lets the test read what Watch logs while it runs.
type syncWriter struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

func TestWatchChecksSavesAndStops(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"page": {"name": "Example"}, "status": {"indicator": "minor", "description": "Minor"}}`))
	}))
	defer srv.Close()
	entry := source.Entry{ID: "statuspage " + srv.URL, Kind: "statuspage", URL: srv.URL}
	cfg := config.Config{Interval: time.Minute, Sources: []source.Entry{entry}}
	dir := t.TempDir()
	snapshot, err := state.LoadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	log := &syncWriter{}
	done := make(chan error)
	go func() {
		done <- Watch(ctx, cfg, source.NewChecker(srv.Client(), time.Second, 0), nil, emptyMarks(t), emptySettings(t), snapshot, log)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(log.String(), "checked:") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := "watching 1 page every 1m\nchecked: 1 issue (Example: Minor)\n"
	if got := log.String(); got != want {
		t.Fatalf("log = %q, want %q", got, want)
	}
	saved, err := state.LoadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, complete := saved.Restore(cfg.Sources); !complete || got[0].Indicator != source.Minor {
		t.Fatalf("saved %+v (complete %v)", got, complete)
	}
}
