package state

import (
	"os"
	"path/filepath"
	"testing"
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
