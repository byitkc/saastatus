// Package state is what saastatus keeps between runs: starred pages, hidden and acknowledged
// incidents, TUI settings and the last check's statuses here, notification state in package
// notify. All of it lives in Dir.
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

	"github.com/byitkc/saastatus/internal/source"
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

// Snapshot is the last check of every page and when it ran, saved as statuses.json.
type Snapshot struct {
	path string
	// CheckedAt is when the saved check ran; zero when none is saved.
	CheckedAt time.Time
	statuses  map[string]savedStatus // by source id
}

type snapshotFile struct {
	CheckedAt time.Time     `json:"checked_at"`
	Statuses  []savedStatus `json:"statuses"`
}

// savedStatus is a Status without its Filter, which doesn't serialize; Filter keeps the
// filter's String to tell whether the source's filter changed since.
type savedStatus struct {
	ID          string        `json:"id"`
	DisplayName string        `json:"display_name,omitempty"`
	Filter      string        `json:"filter,omitempty"`
	Report      source.Report `json:"report"`
	Error       string        `json:"error,omitempty"`
	Failures    int           `json:"failures,omitempty"`
	ReadAt      time.Time     `json:"read_at,omitzero"`
}

// LoadSnapshot reads the statuses saved in dir; none are saved yet when the file doesn't exist.
func LoadSnapshot(dir string) (*Snapshot, error) {
	s := &Snapshot{path: filepath.Join(dir, "statuses.json"), statuses: map[string]savedStatus{}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f snapshotFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	s.CheckedAt = f.CheckedAt
	for _, st := range f.Statuses {
		s.statuses[st.ID] = st
	}
	return s, nil
}

// Restore returns a status per entry, in entry order: the saved one when the entry is
// configured as it was when saved, else source.Pending. complete reports whether every entry
// had one.
func (s *Snapshot) Restore(entries []source.Entry) (statuses []source.Status, complete bool) {
	statuses = make([]source.Status, len(entries))
	complete = !s.CheckedAt.IsZero()
	for i, e := range entries {
		saved, ok := s.statuses[e.ID]
		if !ok || saved.DisplayName != e.DisplayName || saved.Filter != e.Filter.String() {
			statuses[i] = source.Pending(e)
			complete = false
			continue
		}
		statuses[i] = source.Status{Entry: e, Report: saved.Report, Error: saved.Error, Failures: saved.Failures, ReadAt: saved.ReadAt}
	}
	return statuses, complete
}

// Save replaces the saved statuses with statuses, checked at at. The file is replaced
// atomically, so quitting mid-save never leaves it corrupt. When saving fails the snapshot
// still holds for this run.
func (s *Snapshot) Save(at time.Time, statuses []source.Status) error {
	s.CheckedAt = at
	s.statuses = make(map[string]savedStatus, len(statuses))
	f := snapshotFile{CheckedAt: at, Statuses: make([]savedStatus, len(statuses))}
	for i, st := range statuses {
		saved := savedStatus{
			ID: st.ID, DisplayName: st.DisplayName, Filter: st.Filter.String(),
			Report: st.Report, Error: st.Error, Failures: st.Failures, ReadAt: st.ReadAt,
		}
		f.Statuses[i] = saved
		s.statuses[st.ID] = saved
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".statuses-*.json")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(data, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), s.path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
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

// Ack is what an incident looked like when it was acknowledged.
type Ack struct {
	// UpdatedAt is the vendor's last update; zero when the page doesn't say.
	UpdatedAt time.Time `json:"updated_at"`
	Status    string    `json:"status,omitempty"`
	Impact    string    `json:"impact,omitempty"`
}

// Acks are the acknowledged incidents by id ("<source id> <incident id>"), saved as acks.json.
type Acks struct {
	path string
	acks map[string]Ack
}

// LoadAcks reads the acknowledgements saved in dir; none are saved yet when the file doesn't
// exist.
func LoadAcks(dir string) (*Acks, error) {
	a := &Acks{path: filepath.Join(dir, "acks.json"), acks: map[string]Ack{}}
	data, err := os.ReadFile(a.path)
	if errors.Is(err, fs.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &a.acks); err != nil {
		return nil, fmt.Errorf("%s: %w", a.path, err)
	}
	if a.acks == nil {
		a.acks = map[string]Ack{} // the file held null
	}
	return a, nil
}

// Get returns id's acknowledgement; false when id isn't acknowledged.
func (a *Acks) Get(id string) (Ack, bool) {
	ack, ok := a.acks[id]
	return ack, ok
}

// IDs returns every acknowledged id, unordered.
func (a *Acks) IDs() []string {
	ids := make([]string, 0, len(a.acks))
	for id := range a.acks {
		ids = append(ids, id)
	}
	return ids
}

// Change acknowledges set and forgets drop, saving once when anything changed. When saving
// fails the change still holds for this run.
func (a *Acks) Change(set map[string]Ack, drop []string) error {
	changed := false
	for _, id := range drop {
		if _, ok := a.acks[id]; ok {
			delete(a.acks, id)
			changed = true
		}
	}
	for id, ack := range set {
		if prev, ok := a.acks[id]; !ok || prev != ack {
			a.acks[id] = ack
			changed = true
		}
	}
	if !changed {
		return nil
	}
	data, err := json.MarshalIndent(a.acks, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(a.path, append(data, '\n'), 0o644)
}
