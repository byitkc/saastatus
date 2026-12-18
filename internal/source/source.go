// Package source reads public status pages. Each supported format is an Adapter; Checker runs
// every configured page through its adapter and turns failures into per-page errors.
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Indicator is a page's overall state, as Atlassian Statuspage names it.
type Indicator string

const (
	None        Indicator = "none"
	Minor       Indicator = "minor"
	Major       Indicator = "major"
	Critical    Indicator = "critical"
	Maintenance Indicator = "maintenance"
	// Unknown means the check failed; adapters never report it.
	Unknown Indicator = "unknown"
)

// Rank orders indicators worst first.
func (i Indicator) Rank() int {
	switch i {
	case Critical:
		return 0
	case Major:
		return 1
	case Minor:
		return 2
	case Maintenance:
		return 3
	case Unknown:
		return 4
	default:
		return 5
	}
}

// Label is the indicator as a short human word.
func (i Indicator) Label() string {
	switch i {
	case None:
		return "Operational"
	case Minor:
		return "Minor"
	case Major:
		return "Major"
	case Critical:
		return "Critical"
	case Maintenance:
		return "Maintenance"
	default:
		return "Error"
	}
}

// Component is a component that is not operational.
type Component struct {
	Name   string
	Status string
}

// Incident is an unresolved incident or an in-progress maintenance.
type Incident struct {
	// ID identifies the incident within its page across checks.
	ID     string
	Name   string
	Status string
	Impact string
	URL    string
	// StartedAt is when the incident began, or a maintenance's (possibly upcoming) scheduled
	// start; zero when the page doesn't say.
	StartedAt time.Time
	// UpdatedAt is zero when the page doesn't say.
	UpdatedAt time.Time
	// EndsAt is when a maintenance is scheduled to end; zero when the page doesn't say.
	EndsAt time.Time
	// Update is the text of the vendor's latest update; empty when the page doesn't say.
	Update string
	// Components names the components it affects, as Report.Components names them; empty when
	// the page doesn't say.
	Components []string
}

// Report is what an adapter learned from one status page.
type Report struct {
	Name        string
	PageURL     string
	Indicator   Indicator
	Description string
	// Components holds non-operational leaf components only.
	Components []Component
	// Incidents holds unresolved incidents, then in-progress maintenances.
	Incidents []Incident
	// Upcoming holds scheduled maintenances that haven't started, soonest first as the page
	// lists them; the Checker keeps the ones within its lookahead.
	Upcoming []Incident
	// Hidden counts the affected components and incidents the entry's Filter left out.
	Hidden int
}

// Adapter reads one status page format. Check returns an error when the page cannot be read.
// Detect returns nil when url is a page in the adapter's format, else why it isn't.
type Adapter interface {
	Check(ctx context.Context, url string) (Report, error)
	Detect(ctx context.Context, url string) error
}

// Entry is one configured status page.
type Entry struct {
	// ID is "<kind> <url>", unique per configured page.
	ID   string
	Kind string
	// URL has no trailing slash.
	URL string
	// DisplayName overrides the page's own name when set.
	DisplayName string
	// Filter limits the components shown; nil shows them all.
	Filter *Filter
}

// Status is the outcome of checking one Entry.
type Status struct {
	Entry
	Report
	// Error is empty unless the last check failed. Indicator is then Unknown, unless the status
	// is stale: it keeps the last good Report (see Carry).
	Error string
	// Failures counts the checks in a row that failed; 0 after one that didn't.
	Failures int
	// ReadAt is when Report was read; zero when it never was.
	ReadAt time.Time
}

// Stale reports whether the last check failed and the status shows an earlier check's report.
func (s Status) Stale() bool { return s.Error != "" && s.Indicator != Unknown }

// MaxFailures is how many checks in a row may fail before a page shows as unreachable; until
// then it keeps its last good report, marked stale.
const MaxFailures = 3

// Carry returns next, in its order, with each failed check resolved against prev's status of the
// same page: it counts the failures in a row and, while there are fewer than MaxFailures, keeps
// the last good report.
func Carry(prev, next []Status) []Status {
	byID := make(map[string]Status, len(prev))
	for _, p := range prev {
		byID[p.ID] = p
	}
	out := make([]Status, len(next))
	for i, s := range next {
		if s.Error != "" {
			p, ok := byID[s.ID]
			s.Failures = 1
			if ok && p.Error != "" {
				s.Failures = p.Failures + 1
			}
			if ok && p.Indicator != Unknown && s.Failures < MaxFailures {
				s.Report, s.ReadAt = p.Report, p.ReadAt
			}
		}
		out[i] = s
	}
	return out
}

// newAdapters returns an adapter for each supported kind.
func newAdapters(client *http.Client) map[string]Adapter {
	return map[string]Adapter{
		"aws":        aws{client: client},
		"statuspage": statuspage{client: client},
		"statusio":   &statusio{client: client, pages: map[string]statusioPage{}},
		"microsoft":  microsoft{client: client},
		"railway":    railway{client: client},
	}
}

// Kinds lists the supported kinds, sorted.
func Kinds() []string { return slices.Sorted(maps.Keys(newAdapters(nil))) }

// Supported reports whether kind has an adapter.
func Supported(kind string) bool {
	_, ok := newAdapters(nil)[kind]
	return ok
}

// NormalizeURL trims spaces and trailing slashes from a page URL and checks that it is an
// absolute http(s) URL.
func NormalizeURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u, err := url.Parse(trimmed); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%q is not an http(s) URL", raw)
	}
	return trimmed, nil
}

// Checker checks entries with the registered adapters.
type Checker struct {
	adapters  map[string]Adapter
	timeout   time.Duration
	lookahead time.Duration
}

// NewChecker gives each check its own timeout, and keeps the upcoming maintenances that start
// within lookahead (none when it is 0).
func NewChecker(client *http.Client, timeout, lookahead time.Duration) *Checker {
	return &Checker{adapters: newAdapters(client), timeout: timeout, lookahead: lookahead}
}

// retryDelay is the pause before a check's one retry.
var retryDelay = time.Second

// retryable reports whether err may pass on its own: a server error, or a request that failed
// for a reason other than the check running out of time.
func retryable(err error) bool {
	var status httpError
	if errors.As(err, &status) {
		return status.Code >= 500
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled)
}

// Detect finds the kind of the page at url (as NormalizeURL returns it) by trying every adapter at
// once, each within the checker's timeout. It returns the first matching kind in Kinds order, else
// an error saying why each kind didn't match.
func (c *Checker) Detect(ctx context.Context, url string) (string, error) {
	kinds := slices.Sorted(maps.Keys(c.adapters))
	errs := make([]error, len(kinds))
	var wg sync.WaitGroup
	for i, kind := range kinds {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, c.timeout)
			defer cancel()
			errs[i] = c.adapters[kind].Detect(ctx, url)
		})
	}
	wg.Wait()
	reasons := make([]string, len(kinds))
	for i, kind := range kinds {
		if errs[i] == nil {
			return kind, nil
		}
		reasons[i] = kind + ": " + c.describe(errs[i])
	}
	return "", fmt.Errorf("no supported status page found (%s)", strings.Join(reasons, "; "))
}

// DetectAll runs Detect on every url concurrently and returns the kinds and errors in url order.
func (c *Checker) DetectAll(ctx context.Context, urls []string) ([]string, []error) {
	kinds := make([]string, len(urls))
	errs := make([]error, len(urls))
	var wg sync.WaitGroup
	for i, url := range urls {
		wg.Go(func() { kinds[i], errs[i] = c.Detect(ctx, url) })
	}
	wg.Wait()
	return kinds, errs
}

// CheckAll checks every entry concurrently and returns their statuses in entry order.
func (c *Checker) CheckAll(ctx context.Context, entries []Entry) []Status {
	out := make([]Status, len(entries))
	var wg sync.WaitGroup
	for i, entry := range entries {
		wg.Go(func() { out[i] = c.check(ctx, entry) })
	}
	wg.Wait()
	return out
}

func (c *Checker) check(ctx context.Context, entry Entry) Status {
	adapter, ok := c.adapters[entry.Kind]
	if !ok {
		return failed(entry, fmt.Sprintf("Unsupported source kind %q", entry.Kind))
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	report, err := adapter.Check(ctx, entry.URL)
	if err != nil && retryable(err) {
		// Once, within the same timeout.
		select {
		case <-time.After(retryDelay):
			report, err = adapter.Check(ctx, entry.URL)
		case <-ctx.Done():
		}
	}
	if err != nil {
		return failed(entry, c.describe(err))
	}
	if entry.DisplayName != "" {
		report.Name = entry.DisplayName
	}
	now := time.Now()
	report.Upcoming = within(report.Upcoming, now, c.lookahead)
	report = entry.Filter.Apply(report)
	return Status{Entry: entry, Report: report, ReadAt: now}
}

// within keeps the maintenances that start before now+lookahead and haven't ended by now. One
// without a start time can't be placed, so it is left out.
func within(upcoming []Incident, now time.Time, lookahead time.Duration) []Incident {
	if lookahead <= 0 {
		return nil
	}
	var out []Incident
	for _, m := range upcoming {
		if m.StartedAt.IsZero() || !m.StartedAt.Before(now.Add(lookahead)) || !m.EndsAt.IsZero() && !m.EndsAt.After(now) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// describe words an adapter's error for display: a timeout as such, a request error without
// the method and URL it repeats.
func (c *Checker) describe(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf("Timed out after %s", c.timeout)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return err.Error()
}

// Pending is the status shown for an entry that has not been checked yet.
func Pending(entry Entry) Status {
	return Status{Entry: entry, Report: Report{Name: displayName(entry), PageURL: entry.URL, Indicator: Unknown}}
}

func failed(entry Entry, msg string) Status {
	s := Pending(entry)
	s.Error = msg
	return s
}

func displayName(entry Entry) string {
	if entry.DisplayName != "" {
		return entry.DisplayName
	}
	return hostname(entry.URL)
}

func hostname(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return raw
}

// maxBody caps how much of a response is read.
const maxBody = 16 << 20

const userAgent = "saastatus (+https://github.com/byitkc/saastatus)"

// httpError is a non-2xx response.
type httpError struct{ Code int }

func (e httpError) Error() string { return fmt.Sprintf("HTTP %d", e.Code) }

// get fetches target and returns its body; a non-2xx response is an httpError.
func get(ctx context.Context, client *http.Client, target, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", userAgent)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, httpError{res.StatusCode}
	}
	return io.ReadAll(io.LimitReader(res.Body, maxBody))
}

// parseTime reads an RFC 3339 timestamp; anything else is the zero time.
func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// firstTime is the first of values that parses as RFC 3339; zero when none does.
func firstTime(values ...string) time.Time {
	for _, v := range values {
		if t := parseTime(v); !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}
