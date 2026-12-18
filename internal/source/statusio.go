package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Status.io: the public `https://api.status.io/1.0/status/<page id>`. The configured URL is the
// hosted status page; its HTML names the page id (`statuspage_id: "…"`) and its title.
type statusio struct {
	client *http.Client
	api    string // empty means statusioAPI

	mu sync.Mutex
	// pages caches page ids and names by configured URL: each page's HTML is read once per run.
	pages map[string]statusioPage
}

const statusioAPI = "https://api.status.io/1.0/status/"

type statusioPage struct {
	ID   string
	Name string
}

// statusioIndicators maps Status.io status codes, for the page, components and incident updates.
var statusioIndicators = map[int]Indicator{
	100: None,
	200: Maintenance,
	300: Minor,
	400: Major,
	500: Critical,
	600: Critical,
}

// statusioStates maps Status.io incident states.
var statusioStates = map[int]string{
	100: "investigating",
	200: "identified",
	300: "monitoring",
	400: "resolved",
}

const (
	statusioOperational = 100
	// statusioResolved is the incident state of a resolving update. The API can keep such an
	// incident current_active.
	statusioResolved = 400
)

var (
	statusioPageID = regexp.MustCompile(`statuspage_id\s*:\s*["']([a-f0-9]{24})["']`)
	htmlTitle      = regexp.MustCompile(`(?i)<title>([^<]*)</title>`)
)

// pageFromHTML finds the page id and title in a hosted Status.io page.
func pageFromHTML(doc, url string) (statusioPage, error) {
	id := statusioPageID.FindStringSubmatch(doc)
	if id == nil {
		return statusioPage{}, errors.New("No Status.io page id found on the page")
	}
	name := hostname(url)
	if title := htmlTitle.FindStringSubmatch(doc); title != nil {
		if t := strings.TrimSpace(html.UnescapeString(title[1])); t != "" {
			name = t
		}
	}
	return statusioPage{ID: id[1], Name: name}, nil
}

type statusioStatus struct {
	Result struct {
		StatusOverall struct {
			Status     string `json:"status"`
			StatusCode int    `json:"status_code"`
		} `json:"status_overall"`
		Status []struct {
			statusioComponent
			Containers []statusioComponent `json:"containers"`
		} `json:"status"`
		Incidents   []statusioEvent `json:"incidents"`
		Maintenance struct {
			Active   []statusioEvent `json:"active"`
			Upcoming []statusioEvent `json:"upcoming"`
		} `json:"maintenance"`
	} `json:"result"`
}

type statusioComponent struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	StatusCode int    `json:"status_code"`
}

func (c statusioComponent) affected() bool {
	return c.StatusCode != 0 && c.StatusCode != statusioOperational
}

type statusioEvent struct {
	ID            string `json:"_id"`
	Name          string `json:"name"`
	CurrentActive *bool  `json:"current_active"`
	DatetimeOpen  string `json:"datetime_open"`
	// PlannedStart and PlannedEnd are a maintenance's window.
	PlannedStart string `json:"datetime_planned_start"`
	PlannedEnd   string `json:"datetime_planned_end"`
	// Messages are oldest first.
	Messages []struct {
		State    int    `json:"state"`
		Status   int    `json:"status"`
		Datetime string `json:"datetime"`
		Details  string `json:"details"`
	} `json:"messages"`
}

// update is the newest update's text.
func (e statusioEvent) update() string {
	if n := len(e.Messages); n > 0 {
		return strings.TrimSpace(e.Messages[n-1].Details)
	}
	return ""
}

// latest returns the newest update's state, status and time (falling back to when it opened).
func (e statusioEvent) latest() (state, status int, at string) {
	at = e.DatetimeOpen
	if n := len(e.Messages); n > 0 {
		m := e.Messages[n-1]
		state, status = m.State, m.Status
		if m.Datetime != "" {
			at = m.Datetime
		}
	}
	return state, status, at
}

// parseStatus reads an api.status.io status body for the hosted page at baseURL.
func parseStatus(body []byte, baseURL string, page statusioPage) (Report, error) {
	var doc statusioStatus
	if err := json.Unmarshal(body, &doc); err != nil {
		return Report{}, fmt.Errorf("reading Status.io status: %w", err)
	}
	r := doc.Result

	var components []Component
	for _, c := range r.Status {
		var regions []Component
		for _, region := range c.Containers {
			if region.affected() {
				regions = append(regions, Component{Name: c.Name + " (" + region.Name + ")", Status: region.Status})
			}
		}
		switch {
		case len(regions) > 0:
			components = append(components, regions...)
		case c.affected():
			components = append(components, Component{Name: c.Name, Status: c.Status})
		}
	}

	var incidents []Incident
	for _, i := range r.Incidents {
		if i.CurrentActive != nil && !*i.CurrentActive {
			continue
		}
		state, status, at := i.latest()
		if state == statusioResolved {
			continue
		}
		incidents = append(incidents, Incident{
			ID:        i.ID,
			Name:      strings.TrimSpace(i.Name),
			Status:    statusioStates[state],
			Impact:    string(statusioIndicators[status]),
			URL:       baseURL + "/pages/incident/" + page.ID + "/" + i.ID,
			StartedAt: parseTime(i.DatetimeOpen),
			UpdatedAt: parseTime(at),
			Update:    i.update(),
		})
	}
	maintenance := func(m statusioEvent, status string, started time.Time) Incident {
		_, _, at := m.latest()
		return Incident{
			ID:        m.ID,
			Name:      strings.TrimSpace(m.Name),
			Status:    status,
			Impact:    string(Maintenance),
			URL:       baseURL,
			StartedAt: started,
			UpdatedAt: parseTime(at),
			EndsAt:    parseTime(m.PlannedEnd),
			Update:    m.update(),
		}
	}
	for _, m := range r.Maintenance.Active {
		incidents = append(incidents, maintenance(m, "in_progress", firstTime(m.PlannedStart, m.DatetimeOpen)))
	}
	var upcoming []Incident
	for _, m := range r.Maintenance.Upcoming {
		// No fallback to datetime_open: that is when it was announced, not when it starts.
		upcoming = append(upcoming, maintenance(m, "scheduled", parseTime(m.PlannedStart)))
	}

	indicator, ok := statusioIndicators[r.StatusOverall.StatusCode]
	if !ok {
		// A code we don't recognize still counts as degraded.
		indicator = Minor
	}
	return Report{
		Name:        page.Name,
		PageURL:     baseURL,
		Indicator:   indicator,
		Description: r.StatusOverall.Status,
		Components:  components,
		Incidents:   incidents,
		Upcoming:    upcoming,
	}, nil
}

func (s *statusio) resolvePage(ctx context.Context, url string) (statusioPage, error) {
	s.mu.Lock()
	page, ok := s.pages[url]
	s.mu.Unlock()
	if ok {
		return page, nil
	}
	body, err := get(ctx, s.client, url, "text/html")
	if err != nil {
		return statusioPage{}, err
	}
	page, err = pageFromHTML(string(body), url)
	if err != nil {
		return statusioPage{}, err
	}
	s.mu.Lock()
	s.pages[url] = page
	s.mu.Unlock()
	return page, nil
}

func (s *statusio) Detect(ctx context.Context, url string) error {
	_, err := s.resolvePage(ctx, url)
	return err
}

func (s *statusio) Check(ctx context.Context, url string) (Report, error) {
	page, err := s.resolvePage(ctx, url)
	if err != nil {
		return Report{}, err
	}
	api := s.api
	if api == "" {
		api = statusioAPI
	}
	body, err := get(ctx, s.client, api+page.ID, "application/json")
	if err != nil {
		return Report{}, err
	}
	return parseStatus(body, url, page)
}
