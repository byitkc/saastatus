// Package state is what saastatus keeps between runs: starred pages here, notification state in
// package notify. Both live in Dir.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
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

// Stars is the set of starred source ids ("<kind> <url>"), saved as stars.json. Ids of sources
// no longer configured are kept, so a source re-added later is starred again.
type Stars struct {
	path string
	ids  map[string]bool
}

// LoadStars reads the stars saved in dir; none are saved yet when the file doesn't exist.
func LoadStars(dir string) (*Stars, error) {
	s := &Stars{path: filepath.Join(dir, "stars.json"), ids: map[string]bool{}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	for _, id := range ids {
		s.ids[id] = true
	}
	return s, nil
}

// Has reports whether id is starred.
func (s *Stars) Has(id string) bool { return s.ids[id] }

// Toggle stars or unstars id and saves the set. When saving fails the change still holds for
// this run.
func (s *Stars) Toggle(id string) error {
	if s.ids[id] {
		delete(s.ids, id)
	} else {
		s.ids[id] = true
	}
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
