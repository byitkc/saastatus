package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/byitkc/saastatus/internal/source"
)

func TestParseSources(t *testing.T) {
	cfg, err := Parse([]byte(`
interval: 2m
sources:
  - kind: statuspage
    url: https://a.test/
  - kind: StatusPage
    url: https://b.test
  - kind: rss
    url: https://c.test/feed
    name: " Feed "
  - kind: statuspage
    url: https://a.test
  - kind: RSS
    url: https://d.test
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []source.Entry{
		{ID: "statuspage https://a.test", Kind: "statuspage", URL: "https://a.test"},
		{ID: "statuspage https://b.test", Kind: "statuspage", URL: "https://b.test"},
		{ID: "rss https://c.test/feed", Kind: "rss", URL: "https://c.test/feed", DisplayName: "Feed"},
		{ID: "rss https://d.test", Kind: "rss", URL: "https://d.test"},
	}
	if !reflect.DeepEqual(cfg.Sources, want) {
		t.Errorf("sources = %+v", cfg.Sources)
	}
	if !reflect.DeepEqual(cfg.UnknownKinds, []string{"rss"}) {
		t.Errorf("unknown kinds = %v", cfg.UnknownKinds)
	}
	if cfg.Interval != 2*time.Minute || cfg.Timeout != DefaultTimeout {
		t.Errorf("interval %s, timeout %s", cfg.Interval, cfg.Timeout)
	}
}

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Interval: defaultInterval, Timeout: DefaultTimeout, MaintenanceLookahead: DefaultLookahead,
		Notifications: Notifications{Desktop: true, Sound: true},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got %+v", cfg)
	}
	cfg, err = Parse([]byte("notifications:\n  desktop: false\n  alert_sound: ~/a.wav\n"))
	if err != nil || cfg.Notifications != (Notifications{Desktop: false, Sound: true, AlertSound: "~/a.wav"}) {
		t.Errorf("got %+v, %v", cfg.Notifications, err)
	}
}

func TestParseRejects(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, want string }{
		"unknown key":    {"interavl: 5m\n", "interavl"},
		"short interval": {"interval: 30s\n", "outside 1m0s to 10m0s"},
		"long interval":  {"interval: 15m\n", "outside 1m0s to 10m0s"},
		"bad duration":   {"interval: soon\n", "soon"},
		"zero timeout":   {"timeout: 0s\n", "positive"},
		"missing url":    {"sources:\n  - kind: statusio\n", "sources[0]: url is required"},
		"not http":       {"sources:\n  - kind: statuspage\n    url: status.example.test\n", "not an http(s) URL"},
		"missing kind":   {"sources:\n  - url: https://a.test/\n", "sources[0]: kind is required, one of aws, microsoft, railway, statusio, statuspage (saastatus-kind https://a.test finds it)"},
		"empty pattern":  {"sources:\n  - kind: statuspage\n    url: https://a.test\n    components: [\"\"]\n", "sources[0].components: empty component pattern"},
	} {
		if _, err := Parse([]byte(tc.yaml)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want it to mention %q", name, err, tc.want)
		}
	}
}

func TestLoadOrCreateWritesDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.yaml")
	cfg, created, err := LoadOrCreate(path)
	if err != nil || !created {
		t.Fatalf("created %v, err %v", created, err)
	}
	if len(cfg.Sources) == 0 || len(cfg.UnknownKinds) != 0 {
		t.Errorf("default sources = %+v, unknown kinds %v", cfg.Sources, cfg.UnknownKinds)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(Default) {
		t.Errorf("written file differs: %v", err)
	}
	if _, created, err := LoadOrCreate(path); err != nil || created {
		t.Errorf("second load: created %v, err %v", created, err)
	}
}

func TestSetKinds(t *testing.T) {
	in := `# watch these
sources:
  - url: https://a.test   # first
    name: A
  - kind: statuspage
    url: https://b.test
  - name: C
    url: https://c.test
  - kind: ""
    url: https://d.test
  - {url: https://e.test}
  - url: https://f.test
`
	missing, err := FindMissingKinds([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, m := range missing {
		urls = append(urls, m.URL)
	}
	if want := []string{"https://a.test", "https://c.test", "https://f.test"}; !slices.Equal(urls, want) {
		t.Fatalf("missing = %v, want %v", urls, want)
	}
	got := string(SetKinds([]byte(in), missing, []string{"statusio", "statuspage", ""}))
	want := `# watch these
sources:
  - kind: statusio
    url: https://a.test   # first
    name: A
  - kind: statuspage
    url: https://b.test
  - kind: statuspage
    name: C
    url: https://c.test
  - kind: ""
    url: https://d.test
  - {url: https://e.test}
  - url: https://f.test
`
	if got != want {
		t.Errorf("SetKinds =\n%s\nwant\n%s", got, want)
	}
}
