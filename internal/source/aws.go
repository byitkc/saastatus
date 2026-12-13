package source

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// The AWS Health Dashboard, health.aws.amazon.com: `/public/currentevents` on the configured
// URL's host lists the public events under way, each in one region (its ARN's), naming the
// services it affects. There is no page-wide status; it is the worst status among the events.
//
// Components are named `<region code> / <service>`, e.g. `us-east-1 / Amazon EC2`, so a
// `components` filter can pick regions; events not tied to a region are in `global`.
type aws struct{ client *http.Client }

const awsEventsPath = "/public/currentevents"

// awsStatuses maps the dashboard's numeric statuses to indicators; "0" is resolved.
var awsStatuses = map[string]Indicator{
	"1": Minor,    // informational
	"2": Major,    // degraded performance
	"3": Critical, // service disruption
}

// awsWords are the dashboard's words for each status.
var awsWords = map[Indicator]string{
	Minor:    "informational",
	Major:    "degraded",
	Critical: "disrupted",
}

var awsDescriptions = map[Indicator]string{
	None:     "All Services Operating Normally",
	Minor:    "Informational Notice",
	Major:    "Degraded Performance",
	Critical: "Service Disruption",
}

type awsEvent struct {
	ARN              string `json:"arn"`
	Date             string `json:"date"`
	RegionName       string `json:"region_name"`
	Status           string `json:"status"`
	ServiceName      string `json:"service_name"`
	Summary          string `json:"summary"`
	ImpactedServices map[string]struct {
		ServiceName string `json:"service_name"`
		Current     string `json:"current"`
	} `json:"impacted_services"`
	EventLog []struct {
		Timestamp int64  `json:"timestamp"`
		Message   string `json:"message"`
	} `json:"event_log"`
}

// region is the event's region code from its ARN (arn:aws:health:<region>::event/…).
func (e awsEvent) region() string {
	if parts := strings.Split(e.ARN, ":"); len(parts) > 3 && parts[3] != "" {
		return parts[3]
	}
	return "global"
}

// decodeUTF16 returns body as UTF-8: the dashboard serves UTF-16 with a byte order mark.
func decodeUTF16(body []byte) []byte {
	var order binary.ByteOrder
	switch {
	case len(body) >= 2 && body[0] == 0xFE && body[1] == 0xFF:
		order = binary.BigEndian
	case len(body) >= 2 && body[0] == 0xFF && body[1] == 0xFE:
		order = binary.LittleEndian
	default:
		return body
	}
	units := make([]uint16, (len(body)-2)/2)
	for i := range units {
		units[i] = order.Uint16(body[2+2*i:])
	}
	return []byte(string(utf16.Decode(units)))
}

// parseAWS reads a currentevents body for the page at baseURL.
func parseAWS(body []byte, baseURL string) (Report, error) {
	var events []awsEvent
	if err := json.Unmarshal(decodeUTF16(body), &events); err != nil {
		return Report{}, fmt.Errorf("reading AWS Health events: %w", err)
	}
	r := Report{Name: "AWS", PageURL: baseURL, Indicator: None}
	// Each component once, at the worst status any event gives it.
	worst := map[string]Indicator{}
	var order []string
	for _, e := range events {
		ind, ok := awsStatuses[e.Status]
		if !ok {
			continue
		}
		if worse(ind, r.Indicator) {
			r.Indicator = ind
		}
		region := e.region()
		var names []string
		affect := func(service string, ind Indicator) {
			name := region + " / " + service
			names = append(names, name)
			if prev, seen := worst[name]; !seen {
				order = append(order, name)
			} else if !worse(ind, prev) {
				return
			}
			worst[name] = ind
		}
		// Impacted services come from a map: sorted, so the order is stable between checks.
		for _, key := range slices.Sorted(maps.Keys(e.ImpactedServices)) {
			if s := e.ImpactedServices[key]; awsStatuses[s.Current] != "" {
				affect(s.ServiceName, awsStatuses[s.Current])
			}
		}
		if len(names) == 0 && e.ServiceName != "" {
			affect(e.ServiceName, ind)
		}
		var started, updated int64
		if d, err := strconv.ParseInt(e.Date, 10, 64); err == nil {
			started, updated = d, d
		}
		update := ""
		for _, l := range e.EventLog {
			if l.Timestamp >= updated {
				updated = l.Timestamp
				if msg := strings.TrimSpace(l.Message); msg != "" {
					update = msg
				}
			}
		}
		var at, startedAt time.Time
		if updated > 0 {
			at = time.Unix(updated, 0)
		}
		if started > 0 {
			startedAt = time.Unix(started, 0)
		}
		name := strings.TrimSpace(e.Summary)
		if e.RegionName != "" {
			name = e.RegionName + ": " + name
		}
		r.Incidents = append(r.Incidents, Incident{
			ID:         e.ARN,
			Name:       name,
			Status:     awsWords[ind],
			Impact:     string(ind),
			URL:        baseURL,
			UpdatedAt:  at,
			StartedAt:  startedAt,
			Update:     update,
			Components: names,
		})
	}
	statuses := map[Indicator]string{Critical: "service_disruption", Major: "degraded_performance", Minor: "informational"}
	for _, name := range order {
		r.Components = append(r.Components, Component{Name: name, Status: statuses[worst[name]]})
	}
	r.Description = awsDescriptions[r.Indicator]
	return r, nil
}

// eventsURL is currentevents on the configured URL's host.
func awsEventsURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	return u.Scheme + "://" + u.Host + awsEventsPath, nil
}

func (a aws) fetch(ctx context.Context, raw string) ([]byte, error) {
	target, err := awsEventsURL(raw)
	if err != nil {
		return nil, err
	}
	return get(ctx, a.client, target, "application/json")
}

func (a aws) Detect(ctx context.Context, url string) error {
	body, err := a.fetch(ctx, url)
	if err != nil {
		return err
	}
	var events []json.RawMessage
	if json.Unmarshal(decodeUTF16(body), &events) != nil {
		return errors.New("Not an AWS Health events list")
	}
	return nil
}

func (a aws) Check(ctx context.Context, url string) (Report, error) {
	body, err := a.fetch(ctx, url)
	if err != nil {
		return Report{}, err
	}
	return parseAWS(body, url)
}
