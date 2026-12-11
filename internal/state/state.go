// Package state is what saastatus keeps between runs: starred pages, hidden incidents and TUI
// settings here, notification state in package notify. All of it lives in Dir.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Dir is $XDG_STATE_HOME/saastatus, else ~/.local/state/saastatus.
func Dir() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "saastatus"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "saastatus"), nil
}

// Set is a set of ids saved as a sorted JSON array.
type Set struct {
	path string
	ids  map[string]bool
}

// LoadStars reads the starred source ids ("<kind> <url>") saved in dir as stars.json. Ids of
// sources no longer configured are kept, so a source re-added later is starred again.
func LoadStars(dir string) (*Set, error) { return load(filepath.Join(dir, "stars.json")) }

// LoadHidden reads the hidden incident ids ("<source id> <incident id>") saved in dir as
// hidden.json.
func LoadHidden(dir string) (*Set, error) { return load(filepath.Join(dir, "hidden.json")) }

// load reads the set saved at path; none is saved yet when the file doesn't exist.
func load(path string) (*Set, error) {
	s := &Set{path: path, ids: map[string]bool{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, id := range ids {
		s.ids[id] = true
	}
	return s, nil
}

// Has reports whether id is in the set.
func (s *Set) Has(id string) bool { return s.ids[id] }

// Toggle adds or removes id and saves the set. When saving fails the change still holds for
// this run.
func (s *Set) Toggle(id string) error {
	if s.ids[id] {
		delete(s.ids, id)
	} else {
		s.ids[id] = true
	}
	return s.save()
}

// Retain drops the ids keep rejects, saving the set when any were dropped.
func (s *Set) Retain(keep func(id string) bool) error {
	dropped := false
	for id := range s.ids {
		if !keep(id) {
			delete(s.ids, id)
			dropped = true
		}
	}
	if !dropped {
		return nil
	}
	return s.save()
}

func (s *Set) save() error {
	ids := make([]string, 0, len(s.ids))
	for id := range s.ids {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	data, err := json.MarshalIndent(ids, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.path, append(data, '\n'), 0o644)
}

// Settings are choices made in the TUI, saved as settings.json.
type Settings struct {
	path string
	// Interval is the check interval last chosen with +/-; zero when none was.
	Interval time.Duration
}

type settingsFile struct {
	Interval string `json:"interval,omitempty"`
}

// LoadSettings reads the settings saved in dir; none are saved yet when the file doesn't exist.
func LoadSettings(dir string) (*Settings, error) {
	s := &Settings{path: filepath.Join(dir, "settings.json")}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f settingsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	if f.Interval != "" {
		if s.Interval, err = time.ParseDuration(f.Interval); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path, err)
		}
	}
	return s, nil
}

// SetInterval saves d as the check interval. When saving fails the change still holds for
// this run.
func (s *Settings) SetInterval(d time.Duration) error {
	s.Interval = d
	data, err := json.MarshalIndent(settingsFile{Interval: d.String()}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.path, append(data, '\n'), 0o644)
}
