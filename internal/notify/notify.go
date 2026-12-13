// Package notify raises a desktop notification and plays a chime when a page's status changes.
// The last notified state per page is kept on disk, so restarting doesn't repeat notifications.
package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/gen2brain/beeep"
)

// Event is one status change worth telling the user about.
type Event struct {
	// Page is the id of the page it is about.
	Page  string
	Title string
	Body  string
	// Recovered is set when the page went back to operational.
	Recovered bool
}

// Diff compares statuses against the last known indicator per page id. It returns the events
// to raise and the next state, which holds only the ids in statuses. A failed check keeps the
// page's last known indicator and raises nothing; a page never seen before counts as operational.
func Diff(prev map[string]source.Indicator, statuses []source.Status) (map[string]source.Indicator, []Event) {
	next := make(map[string]source.Indicator, len(statuses))
	var events []Event
	for _, s := range statuses {
		before, ok := prev[s.ID]
		if !ok {
			before = source.None
		}
		if s.Indicator == source.Unknown {
			next[s.ID] = before
			continue
		}
		next[s.ID] = s.Indicator
		if before == s.Indicator {
			continue
		}
		if s.Indicator == source.None {
			body := s.Description
			if body == "" {
				body = "All Systems Operational"
			}
			events = append(events, Event{Page: s.ID, Title: s.Name + ": recovered", Body: body, Recovered: true})
			continue
		}
		var names []string
		if len(s.Incidents) > 0 {
			for _, i := range s.Incidents[:min(3, len(s.Incidents))] {
				names = append(names, i.Name)
			}
		} else {
			for _, c := range s.Components[:min(3, len(s.Components))] {
				names = append(names, c.Name)
			}
		}
		sep := ", "
		if len(s.Incidents) > 0 {
			sep = "; "
		}
		headline := s.Description
		if headline == "" {
			headline = string(s.Indicator)
		}
		events = append(events, Event{Page: s.ID, Title: s.Name + ": " + headline, Body: strings.Join(names, sep)})
	}
	return next, events
}

// Notifier raises events per the notification settings.
type Notifier struct {
	cfg       config.Notifications
	statePath string
	alert     string
	recovery  string
}

// New prepares a Notifier whose state lives in stateDir.
func New(cfg config.Notifications, stateDir string) (*Notifier, error) {
	n := &Notifier{cfg: cfg, statePath: filepath.Join(stateDir, "state.json")}
	beeep.AppName = "saastatus"
	if cfg.Sound {
		var err error
		if n.alert, err = soundFile(cfg.AlertSound, stateDir, "alert.wav"); err != nil {
			return nil, err
		}
		if n.recovery, err = soundFile(cfg.RecoverySound, stateDir, "recovery.wav"); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// Observe raises an event for every status change since the last call (or the last run) and
// records the new state, then raises extra for each page that had no status change. Failures
// to notify or play a sound are returned, joined; they never stop the remaining events.
func (n *Notifier) Observe(statuses []source.Status, extra []Event) error {
	prev, err := n.load()
	if err != nil {
		return err
	}
	next, events := Diff(prev, statuses)
	events = merge(events, extra)
	var errs []error
	for _, e := range events {
		if n.cfg.Desktop {
			if err := beeep.Notify(e.Title, e.Body, ""); err != nil {
				errs = append(errs, fmt.Errorf("desktop notification: %w", err))
			}
		}
		if n.cfg.Sound {
			file := n.alert
			if e.Recovered {
				file = n.recovery
			}
			if err := play(file); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if err := n.save(next); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// merge appends to events the extra ones about pages events say nothing about: one
// notification per page is enough.
func merge(events, extra []Event) []Event {
	changed := make(map[string]bool, len(events))
	for _, e := range events {
		changed[e.Page] = true
	}
	for _, e := range extra {
		if !changed[e.Page] {
			events = append(events, e)
		}
	}
	return events
}

func (n *Notifier) load() (map[string]source.Indicator, error) {
	data, err := os.ReadFile(n.statePath)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]source.Indicator{}, nil
	}
	if err != nil {
		return nil, err
	}
	state := map[string]source.Indicator{}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("%s: %w", n.statePath, err)
	}
	return state, nil
}

func (n *Notifier) save(state map[string]source.Indicator) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(n.statePath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(n.statePath, data, 0o644)
}
