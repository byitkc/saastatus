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
