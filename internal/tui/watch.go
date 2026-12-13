package tui

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/notify"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
)

// Watch checks every page on the TUI's schedule until ctx is done, without a screen: it saves
// each check and raises its notifications as the TUI does, and logs a line per check to log.
// notifier may be nil. A saved interval replaces cfg's, and a snapshot holding every page delays
// the first check until the interval has passed since it.
func Watch(ctx context.Context, cfg config.Config, checker *source.Checker, notifier *notify.Notifier, marks Marks,
	settings *state.Settings, snapshot *state.Snapshot, log io.Writer) error {
	if settings.Interval != 0 {
		cfg.Interval = config.ClampInterval(settings.Interval)
	}
	statuses, complete := snapshot.Restore(cfg.Sources)
	next := time.Now()
	if complete && !snapshot.CheckedAt.After(next) {
		next = snapshot.CheckedAt.Add(cfg.Interval)
	}
	fmt.Fprintf(log, "watching %d page%s every %s\n", len(cfg.Sources), plural(len(cfg.Sources)), every(cfg.Interval))
	for {
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		checked := checker.CheckAll(ctx, cfg.Sources)
		if ctx.Err() != nil {
			return nil // interrupted mid-check: the results are timeouts, not news
		}
		at := time.Now()
		var lapsed []notify.Event
		var err error
		statuses, lapsed, err = marks.afterCheck(snapshot, statuses, checked, at)
		if err != nil {
			fmt.Fprintln(log, "warning:", oneLine(err.Error()))
		}
		if notifier != nil {
			if err := notifier.Observe(statuses, lapsed); err != nil {
				fmt.Fprintln(log, "warning:", oneLine(err.Error()))
			}
		}
		fmt.Fprintln(log, checkLine(statuses, marks))
		next = at.Add(cfg.Interval)
	}
}

// checkLine sums a check up for the log: the header's text, then each page not operational.
func checkLine(statuses []source.Status, marks Marks) string {
	var pages []string
	for _, st := range order(statuses, marks.group) {
		switch {
		case st.Stale():
			pages = append(pages, fmt.Sprintf("%s: %s (stale: %s)", st.Name, label(st), st.Error))
		case st.Error != "":
			pages = append(pages, fmt.Sprintf("%s: %s", st.Name, st.Error))
		case st.Indicator != source.None:
			pages = append(pages, fmt.Sprintf("%s: %s", st.Name, label(st)))
		}
	}
	line := "checked: " + tallyOf(statuses).text()
	if len(pages) > 0 {
		line += " (" + strings.Join(pages, "; ") + ")"
	}
	return line
}

// Nagios-style exit statuses for --exit-code.
const (
	ExitOK       = 0
	ExitWarning  = 1
	ExitCritical = 2
	ExitUnknown  = 3
)

// ExitCode rates statuses, checked at checkedAt (zero when never), as a Nagios plugin would:
// critical when a page is major or critical, warning when one is minor, unknown when a page
// couldn't be checked or nothing has been, else OK. Maintenance is OK, and a stale page counts
// at its last good status.
func ExitCode(checkedAt time.Time, statuses []source.Status) int {
	if checkedAt.IsZero() {
		return ExitUnknown
	}
	code := ExitOK
	for _, st := range statuses {
		switch st.Indicator {
		case source.Major, source.Critical:
			return ExitCritical
		case source.Minor:
			code = ExitWarning
		case source.Unknown:
			if code == ExitOK {
				code = ExitUnknown
			}
		}
	}
	return code
}
