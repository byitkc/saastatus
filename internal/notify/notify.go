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
	"slices"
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

// pageState is what was last notified about a page, saved in state.json by page id.
type pageState struct {
	Indicator source.Indicator `json:"indicator"`
	// Incidents are the ids of the page's incidents; nil when unknown (a state file from before
	// they were kept), so none of them counts as new.
	Incidents []string `json:"incidents"`
}

// UnmarshalJSON also reads the bare indicator older versions saved.
func (p *pageState) UnmarshalJSON(data []byte) error {
	var ind source.Indicator
	if json.Unmarshal(data, &ind) == nil {
		*p = pageState{Indicator: ind}
		return nil
	}
	type plain pageState
	return json.Unmarshal(data, (*plain)(p))
}

func incidentIDs(incidents []source.Incident) []string {
	ids := make([]string, len(incidents))
	for i, inc := range incidents {
		ids[i] = inc.ID
	}
	return ids
}

// diff compares statuses against what was last notified per page id. It returns the events to
// raise and the next state, which holds only the ids in statuses. A failed check (stale or not)
// keeps the page's last state and raises nothing; a page never seen before counts as operational.
// A page in trouble that stays at the same indicator raises an event for incidents it didn't
// have before.
func diff(prev map[string]pageState, statuses []source.Status) (map[string]pageState, []Event) {
	next := make(map[string]pageState, len(statuses))
	var events []Event
	for _, s := range statuses {
		before, ok := prev[s.ID]
		if !ok {
			before = pageState{Indicator: source.None, Incidents: []string{}}
		}
		if s.Error != "" || s.Indicator == source.Unknown {
			next[s.ID] = before
			continue
		}
		next[s.ID] = pageState{Indicator: s.Indicator, Incidents: incidentIDs(s.Incidents)}
		if before.Indicator == s.Indicator {
			if e, ok := newIncidents(s, before.Incidents); ok {
				events = append(events, e)
			}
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

// newIncidents is the event for s's incidents that known doesn't hold, while s is in trouble.
// A nil known holds every incident.
func newIncidents(s source.Status, known []string) (Event, bool) {
	if s.Indicator == source.None || known == nil {
		return Event{}, false
	}
	var names []string
	for _, inc := range s.Incidents {
		if !slices.Contains(known, inc.ID) {
			names = append(names, inc.Name)
		}
	}
	switch len(names) {
	case 0:
		return Event{}, false
	case 1:
		return Event{Page: s.ID, Title: s.Name + ": new incident", Body: names[0]}, true
	default:
		title := fmt.Sprintf("%s: %d new incidents", s.Name, len(names))
		return Event{Page: s.ID, Title: title, Body: strings.Join(names[:min(3, len(names))], "; ")}, true
	}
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
	next, events := diff(prev, statuses)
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

func (n *Notifier) load() (map[string]pageState, error) {
	data, err := os.ReadFile(n.statePath)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]pageState{}, nil
	}
	if err != nil {
		return nil, err
	}
	state := map[string]pageState{}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("%s: %w", n.statePath, err)
	}
	return state, nil
}

func (n *Notifier) save(state map[string]pageState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(n.statePath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(n.statePath, data, 0o644)
}
