package state

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/byitkc/saastatus/internal/source"
)

func TestStarsPersist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "saastatus")
	s, err := LoadStars(dir)
	if err != nil || s.Has("statuspage https://a.test") {
		t.Fatalf("fresh stars: %v, %v", s, err)
	}
	if err := s.Toggle("statuspage https://a.test"); err != nil {
		t.Fatal(err)
	}
	if err := s.Toggle("statusio https://b.test"); err != nil {
		t.Fatal(err)
	}
	if err := s.Toggle("statusio https://b.test"); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadStars(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Has("statuspage https://a.test") || reloaded.Has("statusio https://b.test") {
		t.Errorf("reloaded stars = %v", reloaded.ids)
	}
}

func TestLoadStarsRejectsCorruptFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stars.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadStars(dir); err == nil {
		t.Error("a corrupt stars.json should be an error")
	}
}

func TestRetainSavesOnlyWhenDropping(t *testing.T) {
	dir := t.TempDir()
	s, err := LoadHidden(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Retain(func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "hidden.json")); !os.IsNotExist(err) {
		t.Fatalf("retaining an empty set wrote a file: %v", err)
	}
	for _, id := range []string{"keep", "drop"} {
		if err := s.Toggle(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Retain(func(id string) bool { return id == "keep" }); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadHidden(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Has("keep") || reloaded.Has("drop") {
		t.Errorf("reloaded = %v", reloaded.ids)
	}
}

func TestSnapshotPersist(t *testing.T) {
	dir := t.TempDir()
	s, err := LoadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	filter, err := source.NewFilter([]string{"Europe*"})
	if err != nil {
		t.Fatal(err)
	}
	a := source.Entry{ID: "statuspage https://a.test", Kind: "statuspage", URL: "https://a.test", Filter: filter}
	b := source.Entry{ID: "statusio https://b.test", Kind: "statusio", URL: "https://b.test", DisplayName: "B"}
	if _, complete := s.Restore([]source.Entry{a}); complete {
		t.Fatal("nothing saved yet, but restore is complete")
	}
	updated := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	statuses := []source.Status{
		{Entry: a, Report: source.Report{Name: "A", Indicator: source.Major, Incidents: []source.Incident{{ID: "1", StartedAt: updated.Add(-time.Hour), UpdatedAt: updated, Components: []string{"Europe / API"}}}}},
		{Entry: b, Report: source.Report{Name: "B", Indicator: source.Unknown}, Error: "HTTP 500"},
	}
	at := time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)
	if err := s.Save(at, statuses); err != nil {
		t.Fatal(err)
	}

	reloaded, err := LoadSnapshot(dir)
	if err != nil || !reloaded.CheckedAt.Equal(at) {
		t.Fatalf("reloaded: %v, %v", reloaded, err)
	}
	got, complete := reloaded.Restore([]source.Entry{b, a})
	if !complete || !reflect.DeepEqual(got, []source.Status{statuses[1], statuses[0]}) {
		t.Fatalf("restored %v (complete %v)\nwant %v", got, complete, statuses)
	}

	// A source whose filter changed since gets a pending status.
	other, _ := source.NewFilter([]string{"Asia*"})
	changed := a
	changed.Filter = other
	got, complete = reloaded.Restore([]source.Entry{changed, b})
	if complete || got[0].Error != "" || got[0].Indicator != source.Unknown || got[1].Error != "HTTP 500" {
		t.Fatalf("restore with a changed filter: %v (complete %v)", got, complete)
	}

	if err := os.WriteFile(filepath.Join(dir, "statuses.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSnapshot(dir); err == nil {
		t.Error("a corrupt statuses.json should be an error")
	}
}

func TestSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	s, err := LoadSettings(dir)
	if err != nil || s.Interval != 0 {
		t.Fatalf("fresh settings: %+v, %v", s, err)
	}
	if err := s.SetInterval(150 * time.Second); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadSettings(dir)
	if err != nil || reloaded.Interval != 150*time.Second {
		t.Fatalf("reloaded: %+v, %v", reloaded, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"interval": "soon"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSettings(dir); err == nil {
		t.Error("a bad interval should be an error")
	}
}

func TestAcksPersist(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadAcks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Change(nil, []string{"absent"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "acks.json")); !os.IsNotExist(err) {
		t.Fatalf("a change that changed nothing wrote a file: %v", err)
	}
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	if err := a.Change(map[string]Ack{"p i": {UpdatedAt: at, Status: "identified", Impact: "major"}, "p j": {}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Change(nil, []string{"p j"}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadAcks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ack, ok := reloaded.Get("p i"); !ok || !ack.UpdatedAt.Equal(at) || ack.Status != "identified" || ack.Impact != "major" {
		t.Errorf("reloaded p i = %+v, %v", ack, ok)
	}
	if _, ok := reloaded.Get("p j"); ok {
		t.Error("p j survived being dropped")
	}
}
