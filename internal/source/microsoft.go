package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Microsoft's public service health page, status.cloud.microsoft: one JSON post per card at
// `/api/posts/<card>`. The configured URL's path picks the card: `/m365` (the default) or `/azure`.
//
// The page only posts widespread outages; incidents for a single service appear only in a
// tenant's own Service health.
type microsoft struct{ client *http.Client }

type msCard struct {
	Post    string
	Name    string
	PageURL string
}

// msCards are the cards by URL path. Microsoft 365 is the page's Business or Enterprise card.
var msCards = map[string]msCard{
	"m365":  {Post: "mac", Name: "Microsoft 365", PageURL: "https://status.cloud.microsoft"},
	"azure": {Post: "azure", Name: "Microsoft Azure", PageURL: "https://azure.status.microsoft"},
}

// msIndicators are the page's own status words: "Available" while nothing is posted.
var msIndicators = map[string]Indicator{
	"Available":           None,
	"Operational":         None,
	"Service restored":    None,
	"Service degradation": Major,
}

// cardFor returns the card a configured URL's path names.
func cardFor(raw string) (msCard, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return msCard{}, err
	}
	path := strings.ToLower(strings.Trim(u.Path, "/"))
	if path == "" {
		path = "m365"
	}
	card, ok := msCards[path]
	if !ok {
		return msCard{}, fmt.Errorf("Unknown Microsoft service %q (use /m365 or /azure)", path)
	}
	return card, nil
}

type msPost struct {
	Status           string `json:"Status"`
	Title            string `json:"Title"`
	AuthoredDateTime string `json:"AuthoredDateTime"`
	LastUpdatedTime  string `json:"LastUpdatedTime"`
}

// parsePost reads one `/api/posts/<card>` body; Microsoft reporting its status as Unknown is an
// error, so the card shows as unchecked rather than as an outage.
func parsePost(body []byte, card msCard) (Report, error) {
	var post msPost
	if err := json.Unmarshal(body, &post); err != nil {
		return Report{}, fmt.Errorf("reading Microsoft post: %w", err)
	}
	status := strings.TrimSpace(post.Status)
	if status == "Unknown" {
		return Report{}, errors.New("Microsoft reports this service as Unknown")
	}
	indicator, ok := msIndicators[status]
	if !ok {
		indicator = Minor
	}
	report := Report{
		Name:        card.Name,
		PageURL:     card.PageURL,
		Indicator:   indicator,
		Description: status,
	}
	if indicator != None {
		name := strings.TrimSpace(post.Title)
		if name == "" {
			name = card.Name + ": " + status
		}
		// The post has no id; its title is the closest thing to one.
		report.Incidents = []Incident{{
			ID:        name,
			Name:      name,
			Status:    status,
			Impact:    string(indicator),
			URL:       card.PageURL,
			StartedAt: parseTime(post.AuthoredDateTime),
			UpdatedAt: parseTime(post.LastUpdatedTime),
		}}
	}
	return report, nil
}

// fetch reads the post for the card raw's path names.
func (m microsoft) fetch(ctx context.Context, raw string) ([]byte, msCard, error) {
	card, err := cardFor(raw)
	if err != nil {
		return nil, msCard{}, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, msCard{}, err
	}
	body, err := get(ctx, m.client, u.Scheme+"://"+u.Host+"/api/posts/"+card.Post, "application/json")
	return body, card, err
}

func (m microsoft) Check(ctx context.Context, raw string) (Report, error) {
	body, card, err := m.fetch(ctx, raw)
	if err != nil {
		return Report{}, err
	}
	return parsePost(body, card)
}

func (m microsoft) Detect(ctx context.Context, raw string) error {
	body, _, err := m.fetch(ctx, raw)
	if err != nil {
		return err
	}
	var post msPost
	if json.Unmarshal(body, &post) != nil || post.Status == "" {
		return errors.New("Not a Microsoft service health post")
	}
	return nil
}
