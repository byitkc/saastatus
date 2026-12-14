package tui

import (
	"encoding/json"
	"io"
	"time"

	"github.com/byitkc/saastatus/internal/source"
)

// jsonReport is --json's output: a stable format for status bars and scripts.
type jsonReport struct {
	// CheckedAt is nil when no check has run yet.
	CheckedAt *time.Time  `json:"checked_at"`
	Summary   jsonSummary `json:"summary"`
	Pages     []jsonPage  `json:"pages"`
}

type jsonSummary struct {
	// Indicator is the worst indicator of the pages checked; "none" when all are operational.
	Indicator   source.Indicator `json:"indicator"`
	Text        string           `json:"text"`
	Issues      int              `json:"issues"`
	Unreachable int              `json:"unreachable"`
}

type jsonPage struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	URL         string           `json:"url"`
	Section     string           `json:"section"`
	Indicator   source.Indicator `json:"indicator"`
	Label       string           `json:"label"`
	Description string           `json:"description"`
	Error       string           `json:"error,omitempty"`
	Starred     bool             `json:"starred"`
	Components  []jsonComponent  `json:"components"`
	Incidents   []jsonIncident   `json:"incidents"`
	// HiddenIncidents counts the incidents hidden with x, left out of Incidents.
	HiddenIncidents int `json:"hidden_incidents"`
	// Filtered counts the components and incidents the source's components filter left out.
	Filtered int `json:"filtered"`
}

type jsonComponent struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type jsonIncident struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	Impact     string     `json:"impact"`
	URL        string     `json:"url"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
	Components []string   `json:"components"`
	// Acknowledged is true while an acknowledgement made with the a key still holds.
	Acknowledged bool `json:"acknowledged"`
}

// WriteJSON writes statuses, checked at checkedAt (zero when never), as JSON in the TUI's
// order: starred first, then worst first, fully acknowledged pages after the troubled ones.
// Hidden incidents are left out and counted.
func WriteJSON(w io.Writer, checkedAt time.Time, statuses []source.Status, marks Marks) error {
	t := tallyOf(statuses)
	out := jsonReport{
		Summary: jsonSummary{Indicator: t.worst, Text: t.text(), Issues: t.issues, Unreachable: t.failed},
		Pages:   make([]jsonPage, 0, len(statuses)),
	}
	if checkedAt.IsZero() {
		out.Summary.Text = "Not checked yet"
	} else {
		out.CheckedAt = &checkedAt
	}
	for _, st := range order(statuses, marks.group) {
		page := jsonPage{
			ID:          st.ID,
			Name:        st.Name,
			URL:         st.PageURL,
			Section:     marks.group(st).id(),
			Indicator:   st.Indicator,
			Label:       label(st),
			Description: st.Description,
			Error:       st.Error,
			Starred:     marks.Stars.Has(st.ID),
			Components:  make([]jsonComponent, 0, len(st.Components)),
			Incidents:   make([]jsonIncident, 0, len(st.Incidents)),
			Filtered:    st.Hidden,
		}
		for _, c := range st.Components {
			page.Components = append(page.Components, jsonComponent{Name: c.Name, Status: c.Status})
		}
		for _, inc := range st.Incidents {
			if marks.Hidden.Has(incidentKey(st, inc)) {
				page.HiddenIncidents++
				continue
			}
			ji := jsonIncident{
				ID: inc.ID, Name: inc.Name, Status: inc.Status, Impact: inc.Impact, URL: inc.URL,
				Components: inc.Components, Acknowledged: marks.acked(st, inc),
			}
			if ji.Components == nil {
				ji.Components = []string{}
			}
			if !inc.StartedAt.IsZero() {
				ji.StartedAt = &inc.StartedAt
			}
			if !inc.UpdatedAt.IsZero() {
				ji.UpdatedAt = &inc.UpdatedAt
			}
			page.Incidents = append(page.Incidents, ji)
		}
		out.Pages = append(out.Pages, page)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
