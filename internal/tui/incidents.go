package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"github.com/byitkc/saastatus/internal/source"
)

// incidentKeys is the help while the details pane has the keyboard.
type incidentKeys struct{ keyMap }

func (k incidentKeys) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.OpenIncident, k.Ack, k.Hide, k.Reveal, k.Back, k.Help, k.Quit}
}

func (k incidentKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom},
		{k.ScrollUp, k.ScrollDown},
		{k.OpenIncident, k.Incident, k.Ack, k.Hide, k.Reveal},
		{k.Back, k.Help, k.Quit},
	}
}

// incidentKey identifies inc in the hidden set. A source id ("<kind> <url>") plus a space
// prefixes only its own incidents' keys: URLs have no spaces.
func incidentKey(st source.Status, inc source.Incident) string { return st.ID + " " + inc.ID }

// shownIncidents is what the details list of st's incidents: hidden ones only while revealed.
// hidden counts the ones left out.
func (m Model) shownIncidents(st source.Status) (shown []source.Incident, hidden int) {
	if m.showHidden {
		return st.Incidents, 0
	}
	for _, inc := range st.Incidents {
		if m.Hidden.Has(incidentKey(st, inc)) {
			hidden++
		} else {
			shown = append(shown, inc)
		}
	}
	return shown, hidden
}

// selectedIncident is the incident under the details cursor; false when there is none.
func (m Model) selectedIncident() (source.Status, source.Incident, bool) {
	st, ok := m.current()
	if !ok {
		return st, source.Incident{}, false
	}
	shown, _ := m.shownIncidents(st)
	if m.incident >= len(shown) {
		return st, source.Incident{}, false
	}
	return st, shown[m.incident], true
}

// focusIncidents gives the details pane the keyboard when the selected page lists incidents.
func (m *Model) focusIncidents() {
	m.focus = true
	m.syncIncident("")
}

// moveIncident puts the details cursor on the shown incident i, kept in range.
func (m *Model) moveIncident(i int) {
	m.incident = max(0, i)
	m.syncIncident("")
}

// syncIncident re-finds the incident with id after the shown incidents changed, else keeps the
// cursor in range. With no incident left to select, the list gets the keyboard back.
func (m *Model) syncIncident(id string) {
	st, _ := m.current()
	shown, _ := m.shownIncidents(st)
	m.incident = max(0, min(m.incident, len(shown)-1))
	for i, inc := range shown {
		if id != "" && inc.ID == id {
			m.incident = i
			break
		}
	}
	if len(shown) == 0 {
		m.focus = false
	}
	m.revealIncident()
}

// toggleHidden hides or unhides the incident under the details cursor.
func (m *Model) toggleHidden() {
	st, inc, ok := m.selectedIncident()
	if !ok {
		return
	}
	if err := m.Hidden.Toggle(incidentKey(st, inc)); err != nil {
		m.warning = oneLine("hidden incidents not saved: " + err.Error())
	}
	m.rebuild() // hiding the last unacknowledged incident fully acknowledges the page
	// A hidden incident drops out of the list unless revealed: the cursor lands on the next one.
	m.syncIncident(inc.ID)
}

// toggleReveal shows or leaves out the hidden incidents, keeping the cursor on its incident.
func (m *Model) toggleReveal() {
	_, inc, _ := m.selectedIncident()
	m.showHidden = !m.showHidden
	m.syncIncident(inc.ID)
	m.clampScroll()
}

// revealIncident scrolls the details so the incident under the cursor is in view.
func (m *Model) revealIncident() {
	if !m.focus {
		return
	}
	lines, spans := m.selectedLines(m.detailWidth())
	if m.incident >= len(spans) {
		return
	}
	start, end := spans[m.incident][0], spans[m.incident][1]
	if m.incident == 0 {
		start = max(0, start-1) // with the INCIDENTS heading
	}
	// The panel's last line becomes a "more lines" notice when anything follows it.
	bottom := m.detailHeight()
	if end < len(lines) {
		bottom--
	}
	if end > m.scroll+bottom {
		m.scroll = end - bottom
	}
	if start < m.scroll {
		m.scroll = start
	}
	m.clampScroll()
}

// pruneHidden forgets hidden incidents a successful check no longer reports, so an id a page
// reuses later (Microsoft's are titles) isn't hidden from the start.
func (k Marks) pruneHidden(statuses []source.Status) error {
	present := map[string]bool{}
	var checked []string
	for _, st := range statuses {
		if st.Error != "" || st.Indicator == source.Unknown {
			continue
		}
		checked = append(checked, st.ID+" ")
		for _, inc := range st.Incidents {
			present[incidentKey(st, inc)] = true
		}
	}
	return k.Hidden.Retain(func(id string) bool {
		if present[id] {
			return true
		}
		for _, prefix := range checked {
			if strings.HasPrefix(id, prefix) {
				return false
			}
		}
		return true
	})
}
