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

// Railway's own status page, status.railway.com: `<url>/api/status` lists active incidents and
// maintenances, each naming the components it affects and how. There is no page-wide status; it
// is the worst impact among them.
type railway struct{ client *http.Client }

// railwayImpacts maps component impacts to indicators, as the page ranks them.
var railwayImpacts = map[string]Indicator{
	"MAJOR_OUTAGE":         Critical,
	"PARTIAL_OUTAGE":       Major,
	"DEGRADED_PERFORMANCE": Minor,
	"UNDER_MAINTENANCE":    Maintenance,
}

// railwayDescriptions are the page's words for each indicator.
var railwayDescriptions = map[Indicator]string{
	None:        "All Systems Operational",
	Minor:       "Degraded Performance",
	Major:       "Partial Outage",
	Critical:    "Major Outage",
	Maintenance: "Under Maintenance",
}

type railwayComponent struct {
	Name      string `json:"name"`
	GroupName string `json:"groupName"`
}

func (c railwayComponent) qualified() string {
	if c.GroupName != "" {
		return c.GroupName + " / " + c.Name
	}
	return c.Name
}

type railwayUpdate struct {
	CreatedAt string `json:"createdAt"`
}

type railwayStatus struct {
	ActiveIncidents []struct {
		Slug       string `json:"slug"`
		Title      string `json:"title"`
		Status     string `json:"status"`
		CreatedAt  string `json:"createdAt"`
		Components []struct {
			railwayComponent
			Impact string `json:"impact"`
		} `json:"components"`
		Updates []railwayUpdate `json:"updates"`
	} `json:"activeIncidents"`
	Maintenances []struct {
		Slug           string `json:"slug"`
		Title          string `json:"title"`
		Status         string `json:"status"`
		ScheduledStart string `json:"scheduledStart"`
		Components     []struct {
			Component railwayComponent `json:"component"`
		} `json:"components"`
		Updates []railwayUpdate `json:"updates"`
	} `json:"maintenances"`
}

// latestUpdate is the newest of the updates' times and since.
func latestUpdate(since string, updates []railwayUpdate) time.Time {
	latest := parseTime(since)
	for _, u := range updates {
		if t := parseTime(u.CreatedAt); t.After(latest) {
			latest = t
		}
	}
	return latest
}

// worse reports whether a is a worse indicator than b.
func worse(a, b Indicator) bool { return a.Rank() < b.Rank() }

// parseRailway reads an /api/status body for the page at baseURL.
func parseRailway(body []byte, baseURL string) (Report, error) {
	var doc railwayStatus
	if err := json.Unmarshal(body, &doc); err != nil {
		return Report{}, fmt.Errorf("reading Railway status: %w", err)
	}
	r := Report{Name: "Railway", PageURL: baseURL, Indicator: None}
	// Each component once, at the worst impact any incident or maintenance gives it.
	worst := map[string]Indicator{}
	var order []string
	affect := func(name string, ind Indicator) {
		if prev, seen := worst[name]; !seen {
			order = append(order, name)
		} else if !worse(ind, prev) {
			return
		}
		worst[name] = ind
	}
	raise := func(ind Indicator) {
		if worse(ind, r.Indicator) {
			r.Indicator = ind
		}
	}

	for _, i := range doc.ActiveIncidents {
		impact := None
		var names []string
		for _, c := range i.Components {
			names = append(names, c.qualified())
			if ind, ok := railwayImpacts[c.Impact]; ok {
				affect(c.qualified(), ind)
				if worse(ind, impact) {
					impact = ind
				}
			}
		}
		if impact == None {
			// An incident still being triaged, or naming no impact, is a notice: minor.
			impact = Minor
		}
		raise(impact)
		r.Incidents = append(r.Incidents, Incident{
			ID:         "incident/" + i.Slug,
			Name:       strings.TrimSpace(i.Title),
			Status:     strings.ToLower(i.Status),
			Impact:     string(impact),
			URL:        baseURL + "/incident/" + i.Slug,
			UpdatedAt:  latestUpdate(i.CreatedAt, i.Updates),
			StartedAt:  parseTime(i.CreatedAt),
			Components: names,
		})
	}
	for _, m := range doc.Maintenances {
		var names []string
		for _, c := range m.Components {
			names = append(names, c.Component.qualified())
		}
		// The list also holds upcoming maintenance; only what is under way affects anything.
		if m.Status == "SCHEDULED" {
			r.Upcoming = append(r.Upcoming, Incident{
				ID:         "maintenance/" + m.Slug,
				Name:       strings.TrimSpace(m.Title),
				Status:     "scheduled",
				Impact:     string(Maintenance),
				URL:        baseURL + "/maintenance/" + m.Slug,
				StartedAt:  parseTime(m.ScheduledStart),
				Components: names,
			})
		}
		if m.Status != "IN_PROGRESS" {
			continue
		}
		for _, name := range names {
			affect(name, Maintenance)
		}
		raise(Maintenance)
		r.Incidents = append(r.Incidents, Incident{
			ID:         "maintenance/" + m.Slug,
			Name:       strings.TrimSpace(m.Title),
			Status:     "in_progress",
			Impact:     string(Maintenance),
			URL:        baseURL + "/maintenance/" + m.Slug,
			UpdatedAt:  latestUpdate(m.ScheduledStart, m.Updates),
			StartedAt:  parseTime(m.ScheduledStart),
			Components: names,
		})
	}

	statuses := map[Indicator]string{
		Critical: "major_outage", Major: "partial_outage", Minor: "degraded_performance", Maintenance: "under_maintenance",
	}
	for _, name := range order {
		r.Components = append(r.Components, Component{Name: name, Status: statuses[worst[name]]})
	}
	r.Description = railwayDescriptions[r.Indicator]
	return r, nil
}

func (rw railway) Detect(ctx context.Context, url string) error {
	body, err := get(ctx, rw.client, url+"/api/status", "application/json")
	if err != nil {
		return err
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(body, &doc) != nil || doc["activeIncidents"] == nil || doc["maintenances"] == nil {
		return errors.New("Not a Railway status API")
	}
	return nil
}

func (rw railway) Check(ctx context.Context, url string) (Report, error) {
	body, err := get(ctx, rw.client, url+"/api/status", "application/json")
	if err != nil {
		return Report{}, err
	}
	return parseRailway(body, url)
}
