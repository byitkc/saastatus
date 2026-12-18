package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Atlassian Statuspage: `<base>/api/v2/summary.json`.
type statuspage struct{ client *http.Client }

const summaryPath = "/api/v2/summary.json"

type summary struct {
	Page struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"page"`
	Status struct {
		Indicator   string `json:"indicator"`
		Description string `json:"description"`
	} `json:"status"`
	Components []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Status  string `json:"status"`
		Group   bool   `json:"group"`
		GroupID string `json:"group_id"`
	} `json:"components"`
	Incidents             []summaryIncident `json:"incidents"`
	ScheduledMaintenances []summaryIncident `json:"scheduled_maintenances"`
}

type summaryIncident struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Impact    string `json:"impact"`
	Shortlink string `json:"shortlink"`
	UpdatedAt string `json:"updated_at"`
	CreatedAt string `json:"created_at"`
	StartedAt string `json:"started_at"`
	// ScheduledFor and ScheduledUntil are a maintenance's window.
	ScheduledFor   string `json:"scheduled_for"`
	ScheduledUntil string `json:"scheduled_until"`
	// IncidentUpdates are newest first.
	IncidentUpdates []struct {
		Body string `json:"body"`
	} `json:"incident_updates"`
	Components []struct {
		Name    string `json:"name"`
		GroupID string `json:"group_id"`
	} `json:"components"`
}

func (s statuspage) Check(ctx context.Context, url string) (Report, error) {
	base := strings.TrimSuffix(url, summaryPath)
	body, err := get(ctx, s.client, base+summaryPath, "application/json")
	if err != nil {
		return Report{}, err
	}
	return parseSummary(body, base)
}

func (s statuspage) Detect(ctx context.Context, url string) error {
	body, err := get(ctx, s.client, strings.TrimSuffix(url, summaryPath)+summaryPath, "application/json")
	if err != nil {
		return err
	}
	var doc summary
	if json.Unmarshal(body, &doc) != nil || doc.Status.Indicator == "" {
		return errors.New("Not a Statuspage summary.json")
	}
	return nil
}

// parseSummary reads a summary.json body served for the page at baseURL.
func parseSummary(body []byte, baseURL string) (Report, error) {
	var doc summary
	if err := json.Unmarshal(body, &doc); err != nil {
		return Report{}, fmt.Errorf("reading summary.json: %w", err)
	}
	pageURL := doc.Page.URL
	if pageURL == "" {
		pageURL = baseURL
	}
	name := doc.Page.Name
	if name == "" {
		name = hostname(baseURL)
	}

	// Pages reuse leaf names across products ("Login"), so each is named by its group.
	groups := map[string]string{}
	for _, c := range doc.Components {
		if c.Group {
			groups[c.ID] = c.Name
		}
	}
	qualified := func(name, groupID string) string {
		if group := groups[groupID]; group != "" {
			return group + " / " + name
		}
		return name
	}
	var components []Component
	for _, c := range doc.Components {
		if c.Group || c.Status == "operational" {
			continue
		}
		components = append(components, Component{Name: qualified(c.Name, c.GroupID), Status: c.Status})
	}

	incident := func(i summaryIncident, started time.Time) Incident {
		link := i.Shortlink
		if link == "" {
			link = pageURL
		}
		var affected []string
		for _, c := range i.Components {
			affected = append(affected, qualified(c.Name, c.GroupID))
		}
		update := ""
		if len(i.IncidentUpdates) > 0 {
			update = strings.TrimSpace(i.IncidentUpdates[0].Body)
		}
		return Incident{
			ID:         i.ID,
			Name:       i.Name,
			Status:     i.Status,
			Impact:     i.Impact,
			URL:        link,
			StartedAt:  started,
			UpdatedAt:  parseTime(i.UpdatedAt),
			EndsAt:     parseTime(i.ScheduledUntil),
			Update:     update,
			Components: affected,
		}
	}
	var incidents, upcoming []Incident
	for _, i := range doc.Incidents {
		incidents = append(incidents, incident(i, firstTime(i.StartedAt, i.CreatedAt)))
	}
	for _, m := range doc.ScheduledMaintenances {
		switch m.Status {
		case "in_progress":
			// Pages disagree on a maintenance's started_at; scheduled_for is its start on all.
			incidents = append(incidents, incident(m, firstTime(m.ScheduledFor, m.StartedAt, m.CreatedAt)))
		case "scheduled":
			upcoming = append(upcoming, incident(m, parseTime(m.ScheduledFor)))
		}
	}

	indicator := Indicator(doc.Status.Indicator)
	switch indicator {
	case None, Minor, Major, Critical, Maintenance:
	default:
		// Something the page reports that we don't recognize still counts as degraded.
		indicator = Minor
	}
	return Report{
		Name:        name,
		PageURL:     pageURL,
		Indicator:   indicator,
		Description: doc.Status.Description,
		Components:  components,
		Incidents:   incidents,
		Upcoming:    upcoming,
	}, nil
}
