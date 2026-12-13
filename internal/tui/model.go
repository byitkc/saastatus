// Package tui is the interactive status board.
package tui

import (
	"context"
	"fmt"
	"image/color"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/notify"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
)

type keyMap struct {
	Up, Down, Top, Bottom   key.Binding
	ScrollUp, ScrollDown    key.Binding
	Refresh, Open, Incident key.Binding
	Slower, Faster          key.Binding
	Star, Fold              key.Binding
	// Focus gives the details pane's incidents the keyboard; Back returns it to the list.
	Focus, Back                key.Binding
	OpenIncident, Hide, Reveal key.Binding
	// AckPage acknowledges a page's incidents from the list; Ack one from the details.
	AckPage, Ack key.Binding
	Help, Quit   key.Binding
}

func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Star, k.AckPage, k.Fold, k.Refresh, k.Open, k.Focus, k.Help, k.Quit}
}

func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom},
		{k.ScrollUp, k.ScrollDown},
		{k.Star, k.AckPage, k.Fold},
		{k.Refresh, k.Slower, k.Faster, k.Open, k.Incident},
		{k.Focus, k.Reveal},
		{k.Help, k.Quit},
	}
}

var keys = keyMap{
	Up:           key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	Down:         key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	Top:          key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", "top")),
	Bottom:       key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", "bottom")),
	ScrollUp:     key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("pgup", "scroll details up")),
	ScrollDown:   key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("pgdn", "scroll details down")),
	Refresh:      key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
	Slower:       key.NewBinding(key.WithKeys("+", "="), key.WithHelp("+", "check less often")),
	Faster:       key.NewBinding(key.WithKeys("-"), key.WithHelp("-", "check more often")),
	Open:         key.NewBinding(key.WithKeys("o", "enter"), key.WithHelp("o", "open page")),
	Incident:     key.NewBinding(key.WithKeys("1", "2", "3", "4", "5", "6", "7", "8", "9"), key.WithHelp("1-9", "open incident")),
	Star:         key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "star")),
	Fold:         key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "fold operational")),
	Focus:        key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "incidents")),
	Back:         key.NewBinding(key.WithKeys("tab", "esc"), key.WithHelp("tab/esc", "back to list")),
	OpenIncident: key.NewBinding(key.WithKeys("o", "enter"), key.WithHelp("o", "open incident")),
	Hide:         key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "hide/unhide")),
	Reveal:       key.NewBinding(key.WithKeys("H"), key.WithHelp("H", "show hidden")),
	AckPage:      key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "ack all")),
	Ack:          key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "ack/unack")),
	Help:         key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "more keys")),
	Quit:         key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
}

// operationalKey selects the folded operational section's header.
const operationalKey = "\x00operational"

// listItem is one line of the list: a section header or a status row.
type listItem struct {
	header bool
	group  group
	count  int // header: statuses in the section
	status int // row: index into Model.statuses
	// key identifies a selectable item across rebuilds: the status id for a row, operationalKey
	// for the folded operational header, empty for a header that can't be selected.
	key string
}

// Model is the Bubble Tea model for the status board.
type Model struct {
	cfg      config.Config
	checker  *source.Checker
	notifier *notify.Notifier // nil when notifications are off
	Marks
	settings *state.Settings
	snapshot *state.Snapshot // the last check, saved for the next run

	statuses []source.Status // in list order
	items    []listItem      // the list's lines, from rebuild
	showOK   bool            // the operational section is unfolded
	selected string          // key of the selected item
	cursor   int             // index into items of the selected item; -1 when nothing is
	offset   int             // first visible line of the list
	scroll   int             // first visible line of the details

	focus      bool // the details pane's incidents have the keyboard
	incident   int  // index into the selected page's shown incidents of the details cursor
	showHidden bool // hidden incidents are listed too

	polling  bool
	polled   bool
	polledAt time.Time
	nextAt   time.Time
	gen      int // bumps with every poll, so a superseded timer is ignored
	now      time.Time
	warning  string // last notification, star or browser failure

	styles  styles
	spinner spinner.Model
	help    help.Model
	width   int
	height  int
}

type (
	pollMsg   struct{ gen int }
	polledMsg struct {
		gen      int
		statuses []source.Status
		at       time.Time
	}
	clockMsg   time.Time
	warningMsg struct{ err error }
)

// New builds the model; notifier may be nil. A saved interval replaces cfg's. The snapshot's
// statuses show until the first check; when it holds every page, that check waits until the
// interval has passed since the snapshot's.
func New(cfg config.Config, checker *source.Checker, notifier *notify.Notifier, marks Marks, settings *state.Settings, snapshot *state.Snapshot) Model {
	if settings.Interval != 0 {
		cfg.Interval = config.ClampInterval(settings.Interval)
	}
	m := Model{
		cfg:      cfg,
		checker:  checker,
		notifier: notifier,
		Marks:    marks,
		settings: settings,
		snapshot: snapshot,
		now:      time.Now(),
		spinner:  spinner.New(spinner.WithSpinner(spinner.Points)),
		help:     help.New(),
		polling:  true, // Init starts the first poll unless the snapshot's is still current
	}
	m.setStyles(true)
	statuses, complete := snapshot.Restore(cfg.Sources)
	m.setStatuses(statuses)
	if complete {
		m.polled, m.polledAt = true, snapshot.CheckedAt
		m.nextAt = m.polledAt.Add(m.cfg.Interval)
		// A snapshot from the future means the clock went back: check now.
		m.polling = !m.nextAt.After(m.now) || m.polledAt.After(m.now)
	}
	return m
}

func (m *Model) setStyles(dark bool) {
	m.styles = newStyles(dark)
	m.spinner.Style = m.styles.heading
	m.help.Styles = help.DefaultStyles(dark)
	m.help.Styles.ShortKey = m.styles.key
	m.help.Styles.FullKey = m.styles.key
}

func (m Model) Init() tea.Cmd {
	next := m.schedule()
	if m.polling {
		next = m.startPoll()
	}
	return tea.Batch(tea.RequestBackgroundColor, next, clock())
}

func clock() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockMsg(t) })
}

// startPoll is the command for poll m.gen; the caller marks m as polling.
func (m Model) startPoll() tea.Cmd {
	gen, checker, entries := m.gen, m.checker, m.cfg.Sources
	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		statuses := checker.CheckAll(context.Background(), entries)
		return polledMsg{gen: gen, statuses: statuses, at: time.Now()}
	})
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.setStyles(msg.IsDark())
		return m, nil

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.SetWidth(msg.Width)
		m.clampScroll()
		return m, nil

	case clockMsg:
		m.now = time.Time(msg)
		return m, clock()

	case spinner.TickMsg:
		if !m.polling {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case pollMsg:
		if msg.gen != m.gen || m.polling {
			return m, nil
		}
		return m.poll()

	case polledMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		if !m.polled {
			// The first results select the top of the list.
			m.selected = ""
		}
		m.polling, m.polled = false, true
		m.warning = "" // a warning lasts until the next poll's notifications
		m.polledAt, m.now = msg.at, msg.at
		m.nextAt = msg.at.Add(m.cfg.Interval)
		if err := m.pruneHidden(msg.statuses); err != nil {
			m.warning = oneLine("hidden incidents not saved: " + err.Error())
		}
		if err := m.snapshot.Save(msg.at, msg.statuses); err != nil {
			m.warning = oneLine("statuses not saved: " + err.Error())
		}
		lapsed := m.reconcileAcks(msg.statuses)
		_, inc, _ := m.selectedIncident()
		m.setStatuses(msg.statuses)
		m.syncIncident(inc.ID)
		cmds := []tea.Cmd{m.schedule()}
		if m.notifier != nil {
			notifier, statuses := m.notifier, msg.statuses
			cmds = append(cmds, func() tea.Msg {
				if err := notifier.Observe(statuses, lapsed); err != nil {
					return warningMsg{err}
				}
				return nil
			})
		}
		return m, tea.Batch(cmds...)

	case warningMsg:
		m.warning = oneLine(msg.err.Error())
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// oneLine joins multi-line errors and player output: the status line has one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (m Model) poll() (tea.Model, tea.Cmd) {
	m.gen++
	m.polling = true
	return m, m.startPoll()
}

// schedule is the timer for the next poll at m.nextAt; it fires for poll m.gen only.
func (m Model) schedule() tea.Cmd {
	gen := m.gen
	return tea.Tick(m.nextAt.Sub(m.now), func(time.Time) tea.Msg { return pollMsg{gen: gen} })
}

// setInterval changes and saves the check interval, kept within bounds, and reschedules the
// next check from the last one: one already due runs now.
func (m Model) setInterval(d time.Duration) (tea.Model, tea.Cmd) {
	d = config.ClampInterval(d)
	if d == m.cfg.Interval {
		return m, nil
	}
	m.cfg.Interval = d
	if err := m.settings.SetInterval(d); err != nil {
		m.warning = oneLine("interval not saved: " + err.Error())
	}
	if m.polling || !m.polled {
		return m, nil // the poll under way schedules the next one
	}
	m.nextAt = m.polledAt.Add(d)
	if !m.nextAt.After(m.now) {
		return m.poll()
	}
	m.gen++ // the old timer no longer fires
	return m, m.schedule()
}

// handleIncidentKey handles the keys the details pane takes while it has the keyboard; false
// leaves msg to the list.
func (m Model) handleIncidentKey(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	switch {
	case key.Matches(msg, keys.Back):
		m.focus = false
	case key.Matches(msg, keys.Up):
		m.moveIncident(m.incident - 1)
	case key.Matches(msg, keys.Down):
		m.moveIncident(m.incident + 1)
	case key.Matches(msg, keys.Top):
		m.moveIncident(0)
	case key.Matches(msg, keys.Bottom):
		st, _ := m.current()
		m.moveIncident(len(st.Incidents)) // clamped to the last shown one
	case key.Matches(msg, keys.OpenIncident):
		if _, inc, ok := m.selectedIncident(); ok {
			return m, openURL(inc.URL), true
		}
	case key.Matches(msg, keys.Hide):
		m.toggleHidden()
	case key.Matches(msg, keys.Ack):
		m.toggleAck()
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.focus {
		if next, cmd, ok := m.handleIncidentKey(msg); ok {
			return next, cmd
		}
	}
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.clampScroll()
	case key.Matches(msg, keys.Up):
		m.selectItem(m.step(m.cursor, -1))
	case key.Matches(msg, keys.Down):
		m.selectItem(m.step(m.cursor, 1))
	case key.Matches(msg, keys.Top):
		m.selectItem(m.step(-1, 1))
	case key.Matches(msg, keys.Bottom):
		m.selectItem(m.step(len(m.items), -1))
	case key.Matches(msg, keys.ScrollUp):
		m.scroll -= max(1, m.detailHeight()/2)
		m.clampScroll()
	case key.Matches(msg, keys.ScrollDown):
		m.scroll += max(1, m.detailHeight()/2)
		m.clampScroll()
	case key.Matches(msg, keys.Refresh):
		if !m.polling {
			return m.poll()
		}
	case key.Matches(msg, keys.Slower):
		return m.setInterval(m.cfg.Interval + config.IntervalStep)
	case key.Matches(msg, keys.Faster):
		return m.setInterval(m.cfg.Interval - config.IntervalStep)
	case key.Matches(msg, keys.Fold):
		m.toggleOperational()
	case key.Matches(msg, keys.AckPage):
		m.togglePageAcks()
	case key.Matches(msg, keys.Focus):
		m.focusIncidents()
	case key.Matches(msg, keys.Reveal):
		m.toggleReveal()
	case key.Matches(msg, keys.Open):
		if m.selected == operationalKey {
			m.toggleOperational()
		} else if st, ok := m.current(); ok {
			return m, openURL(st.PageURL)
		}
	case key.Matches(msg, keys.Star):
		if st, ok := m.current(); ok {
			if err := m.Stars.Toggle(st.ID); err != nil {
				m.warning = oneLine("stars not saved: " + err.Error())
			} else if next := m.step(m.cursor, 1); next >= 0 {
				// Stay where the list was instead of following the page to its new section.
				m.selected = m.items[next].key
			} else if prev := m.step(m.cursor, -1); prev >= 0 {
				m.selected = m.items[prev].key
			}
			m.rebuild()
		}
	case key.Matches(msg, keys.Incident):
		st, ok := m.current()
		shown, _ := m.shownIncidents(st)
		n := int(msg.String()[0] - '1')
		if ok && n < len(shown) {
			return m, openURL(shown[n].URL)
		}
	}
	return m, nil
}

func (m *Model) toggleOperational() {
	m.showOK = !m.showOK
	m.rebuild()
}

// setStatuses replaces the statuses, keeping the selection on the same page.
func (m *Model) setStatuses(statuses []source.Status) {
	m.statuses = statuses
	m.rebuild()
}

// rebuild orders the statuses into sections, lays out the list's lines and re-finds the
// selection. Starred pages are never folded.
func (m *Model) rebuild() {
	m.statuses = order(m.statuses, m.group)
	m.items = nil // a fresh slice: earlier copies of the model share the old one
	for _, sec := range sections(m.statuses, m.group) {
		head := listItem{header: true, group: sec.group, count: sec.end - sec.start, status: -1}
		folded := sec.group == groupOperational && !m.showOK
		if folded {
			head.key = operationalKey
		}
		m.items = append(m.items, head)
		if folded {
			continue
		}
		for i := sec.start; i < sec.end; i++ {
			m.items = append(m.items, listItem{group: sec.group, status: i, key: m.statuses[i].ID})
		}
	}

	m.cursor = -1
	for i, it := range m.items {
		if it.key != "" && it.key == m.selected {
			m.selectItem(i)
			return
		}
	}
	if m.selected != "" {
		// The selected page was folded into the operational section, or the section was
		// unfolded from under its header: select the section's first selectable line.
		for i, it := range m.items {
			if it.group == groupOperational && it.key != "" {
				m.selectItem(i)
				return
			}
		}
	}
	m.selectItem(m.step(-1, 1))
}

// step returns the next selectable item after from in direction dir (±1), or -1.
func (m Model) step(from, dir int) int {
	for i := from + dir; i >= 0 && i < len(m.items); i += dir {
		if m.items[i].key != "" {
			return i
		}
	}
	return -1
}

// selectItem selects items[i]; an i that isn't selectable is ignored.
func (m *Model) selectItem(i int) {
	if i < 0 || i >= len(m.items) || m.items[i].key == "" {
		m.clampScroll()
		return
	}
	if m.items[i].key != m.selected {
		m.scroll, m.focus, m.incident = 0, false, 0
	}
	m.cursor, m.selected = i, m.items[i].key
	m.clampScroll()
}

// current is the selected status; false when a header or nothing is selected.
func (m Model) current() (source.Status, bool) {
	if m.cursor < 0 || m.cursor >= len(m.items) || m.items[m.cursor].header {
		return source.Status{}, false
	}
	return m.statuses[m.items[m.cursor].status], true
}

// openURL opens target in the default browser.
func openURL(target string) tea.Cmd {
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", target)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
		default:
			cmd = exec.Command("xdg-open", target)
		}
		if err := cmd.Start(); err != nil {
			return warningMsg{fmt.Errorf("opening %s: %w", target, err)}
		}
		go cmd.Wait() //nolint:errcheck // the browser's exit status is not ours to report
		return nil
	}
}

// summary is the overall state: a short text and its colour.
func (m Model) summary() (string, color.Color) {
	if len(m.statuses) == 0 {
		return "No status pages", m.styles.unknown
	}
	if !m.polled {
		return "Checking…", m.styles.purple
	}
	t := tallyOf(m.statuses)
	switch {
	case t.worst == source.Major || t.worst == source.Critical:
		return t.text(), m.styles.critical
	case t.issues > 0:
		return t.text(), m.styles.minor
	case t.failed > 0:
		return t.text(), m.styles.unknown
	default:
		return t.text(), m.styles.ok
	}
}

// tally sums statuses up: the pages with an issue (maintenance included), the ones whose check
// failed, and the worst indicator of the ones checked.
type tally struct {
	issues, failed int
	worst          source.Indicator
}

func tallyOf(statuses []source.Status) tally {
	t := tally{worst: source.None}
	for _, s := range statuses {
		switch s.Indicator {
		case source.None:
			continue
		case source.Unknown:
			if s.Error != "" {
				t.failed++
			}
			continue
		}
		t.issues++
		if s.Indicator.Rank() < t.worst.Rank() {
			t.worst = s.Indicator
		}
	}
	return t
}

// text is the tally as the header shows it.
func (t tally) text() string {
	switch {
	case t.issues > 0:
		return fmt.Sprintf("%d issue%s", t.issues, plural(t.issues))
	case t.failed > 0:
		return fmt.Sprintf("%d unreachable", t.failed)
	default:
		return "All operational"
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
