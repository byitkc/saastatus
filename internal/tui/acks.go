package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/byitkc/saastatus/internal/notify"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
)

// Marks are the user's saved marks on pages and incidents.
type Marks struct {
	Stars  *state.Set  // starred page ids
	Hidden *state.Set  // hidden incidents, by incidentKey
	Acks   *state.Acks // acknowledged incidents, by incidentKey
}

// group is the section st is listed in.
func (k Marks) group(st source.Status) group {
	return groupOf(st, k.Stars.Has(st.ID), k.fullyAcked(st))
}

// acked reports whether inc is acknowledged and the acknowledgement still holds. A lapsed one
// counts as gone even before reconcileAcks forgets it, so --once and --json, which never
// reconcile, don't show an escalated or updated incident as acknowledged.
func (k Marks) acked(st source.Status, inc source.Incident) bool {
	ack, ok := k.Acks.Get(incidentKey(st, inc))
	return ok && lapse(ack, inc) == ""
}

// fullyAcked reports whether st is in trouble and every incident is acknowledged or hidden. A
// page without incidents has nothing to acknowledge.
func (k Marks) fullyAcked(st source.Status) bool {
	if st.Indicator == source.None || st.Indicator == source.Unknown || len(st.Incidents) == 0 {
		return false
	}
	for _, inc := range st.Incidents {
		if !k.acked(st, inc) && !k.Hidden.Has(incidentKey(st, inc)) {
			return false
		}
	}
	return true
}

// ackOf is what an acknowledgement of inc records.
func ackOf(inc source.Incident) state.Ack {
	return state.Ack{UpdatedAt: inc.UpdatedAt, Status: inc.Status, Impact: inc.Impact}
}

// lapse is why ack no longer holds for inc, or "" while it does: the incident was escalated to
// a worse impact, or the vendor updated it.
func lapse(ack state.Ack, inc source.Incident) string {
	if source.Indicator(inc.Impact).Rank() < source.Indicator(ack.Impact).Rank() {
		return "escalated"
	}
	if !inc.UpdatedAt.Equal(ack.UpdatedAt) || inc.Status != ack.Status {
		return "updated"
	}
	return ""
}

// toggleAck acknowledges the incident under the details cursor, or takes its acknowledgement
// back.
func (m *Model) toggleAck() {
	st, inc, ok := m.selectedIncident()
	if !ok {
		return
	}
	id := incidentKey(st, inc)
	if m.acked(st, inc) {
		m.changeAcks(nil, []string{id})
	} else {
		m.changeAcks(map[string]state.Ack{id: ackOf(inc)}, nil)
	}
}

// togglePageAcks acknowledges every incident of the selected page, or, when all of them
// already are, takes the acknowledgements back.
func (m *Model) togglePageAcks() {
	st, ok := m.current()
	if !ok || len(st.Incidents) == 0 {
		return
	}
	set := map[string]state.Ack{}
	var drop []string
	for _, inc := range st.Incidents {
		drop = append(drop, incidentKey(st, inc))
		if !m.acked(st, inc) {
			set[incidentKey(st, inc)] = ackOf(inc)
		}
	}
	if len(set) > 0 {
		drop = nil
	}
	m.changeAcks(set, drop)
}

// changeAcks saves the change and re-sorts the list: a page moves in or out of the
// acknowledged section with its last incident.
func (m *Model) changeAcks(set map[string]state.Ack, drop []string) {
	if err := m.Acks.Change(set, drop); err != nil {
		m.warning = oneLine("acknowledgements not saved: " + err.Error())
	}
	m.rebuild()
}

// reconcileAcks forgets the acknowledgements a check ends: of incidents escalated or updated
// since, which it returns as one event per page, and of incidents the page cleared. A page whose
// check failed keeps its acknowledgements.
func (k Marks) reconcileAcks(statuses []source.Status) ([]notify.Event, error) {
	var drop []string
	var events []notify.Event
	var checked []string // incidentKey prefixes of the pages checked
	present := map[string]bool{}
	for _, st := range statuses {
		if st.Error != "" || st.Indicator == source.Unknown {
			continue
		}
		checked = append(checked, st.ID+" ")
		var names []string
		reason := ""
		for _, inc := range st.Incidents {
			id := incidentKey(st, inc)
			present[id] = true
			ack, ok := k.Acks.Get(id)
			if !ok {
				continue
			}
			if why := lapse(ack, inc); why != "" {
				drop = append(drop, id)
				names = append(names, inc.Name)
				reason = why
			}
		}
		if len(names) == 0 {
			continue
		}
		title := fmt.Sprintf("%s: acknowledged incident %s", st.Name, reason)
		if len(names) > 1 {
			title = fmt.Sprintf("%s: %d acknowledged incidents changed", st.Name, len(names))
		}
		events = append(events, notify.Event{Page: st.ID, Title: title, Body: strings.Join(names, "; ")})
	}
	for _, id := range k.Acks.IDs() {
		if present[id] {
			continue
		}
		for _, prefix := range checked {
			if strings.HasPrefix(id, prefix) {
				drop = append(drop, id)
				break
			}
		}
	}
	if err := k.Acks.Change(nil, drop); err != nil {
		return events, fmt.Errorf("acknowledgements not saved: %w", err)
	}
	return events, nil
}

// afterCheck records a check's statuses, carried over prev (see source.Carry): it forgets the
// hidden incidents and acknowledgements the check ends, saves the snapshot, and returns the
// statuses with the events for lapsed acknowledgements. Failures to save are joined in err; the
// statuses and events hold regardless.
func (k Marks) afterCheck(snapshot *state.Snapshot, prev, checked []source.Status, at time.Time) ([]source.Status, []notify.Event, error) {
	statuses := source.Carry(prev, checked)
	var errs []error
	if err := k.pruneHidden(statuses); err != nil {
		errs = append(errs, fmt.Errorf("hidden incidents not saved: %w", err))
	}
	if err := snapshot.Save(at, statuses); err != nil {
		errs = append(errs, fmt.Errorf("statuses not saved: %w", err))
	}
	lapsed, err := k.reconcileAcks(statuses)
	if err != nil {
		errs = append(errs, err)
	}
	return statuses, lapsed, errors.Join(errs...)
}
