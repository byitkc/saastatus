// Package tui is the interactive status board.
package tui

import (
	"context"
	"fmt"
	"image/color"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/byitkc/saastatus/internal/config"
	"github.com/byitkc/saastatus/internal/notify"
	"github.com/byitkc/saastatus/internal/source"
)

type keyMap struct {
	Up, Down, Top, Bottom   key.Binding
	ScrollUp, ScrollDown    key.Binding
	Refresh, Open, Incident key.Binding
	Help, Quit              key.Binding
}

func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Refresh, k.Open, k.Incident, k.Help, k.Quit}
}

func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom},
		{k.ScrollUp, k.ScrollDown},
		{k.Refresh, k.Open, k.Incident},
		{k.Help, k.Quit},
	}
}

var keys = keyMap{
	Up:         key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	Down:       key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	Top:        key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", "top")),
	Bottom:     key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", "bottom")),
	ScrollUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("pgup", "scroll details up")),
	ScrollDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("pgdn", "scroll details down")),
	Refresh:    key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "refresh")),
	Open:       key.NewBinding(key.WithKeys("o", "enter"), key.WithHelp("o", "open page")),
	Incident:   key.NewBinding(key.WithKeys("1", "2", "3", "4", "5", "6", "7", "8", "9"), key.WithHelp("1-9", "open incident")),
	Help:       key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "more keys")),
	Quit:       key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
}

// Model is the Bubble Tea model for the status board.
type Model struct {
	cfg      config.Config
	checker  *source.Checker
	notifier *notify.Notifier // nil when notifications are off

	statuses []source.Status // sorted worst first
	selected string          // id of the selected status
	cursor   int
	offset   int // first visible row of the list
	scroll   int // first visible line of the details

	polling  bool
	polled   bool
	polledAt time.Time
	nextAt   time.Time
	gen      int // bumps with every poll, so a superseded timer is ignored
	now      time.Time
	warning  string // last notification or browser failure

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

// New builds the model; notifier may be nil.
func New(cfg config.Config, checker *source.Checker, notifier *notify.Notifier) Model {
	m := Model{
		cfg:      cfg,
		checker:  checker,
		notifier: notifier,
		now:      time.Now(),
		spinner:  spinner.New(spinner.WithSpinner(spinner.Points)),
		help:     help.New(),
		polling:  true, // Init starts the first poll
	}
	for _, e := range cfg.Sources {
		m.statuses = append(m.statuses, source.Pending(e))
	}
	m.setStyles(true)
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
	return tea.Batch(tea.RequestBackgroundColor, m.startPoll(), clock())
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
			// The first results select the worst page.
			m.selected = ""
		}
		m.polling, m.polled = false, true
		m.warning = "" // a warning lasts until the next poll's notifications
		m.polledAt, m.now = msg.at, msg.at
		m.nextAt = msg.at.Add(m.cfg.Interval)
		m.setStatuses(msg.statuses)
		gen := m.gen
		cmds := []tea.Cmd{tea.Tick(m.cfg.Interval, func(time.Time) tea.Msg { return pollMsg{gen: gen} })}
		if m.notifier != nil {
			notifier, statuses := m.notifier, msg.statuses
			cmds = append(cmds, func() tea.Msg {
				if err := notifier.Observe(statuses); err != nil {
					return warningMsg{err}
				}
				return nil
			})
		}
		return m, tea.Batch(cmds...)

	case warningMsg:
		// Joined errors and player output span lines; the status line has one.
		m.warning = strings.Join(strings.Fields(msg.err.Error()), " ")
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) poll() (tea.Model, tea.Cmd) {
	m.gen++
	m.polling = true
	return m, m.startPoll()
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, keys.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.clampScroll()
	case key.Matches(msg, keys.Up):
		m.move(m.cursor - 1)
	case key.Matches(msg, keys.Down):
		m.move(m.cursor + 1)
	case key.Matches(msg, keys.Top):
		m.move(0)
	case key.Matches(msg, keys.Bottom):
		m.move(len(m.statuses) - 1)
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
	case key.Matches(msg, keys.Open):
		if st, ok := m.current(); ok {
			return m, openURL(st.PageURL)
		}
	case key.Matches(msg, keys.Incident):
		st, ok := m.current()
		n := int(msg.String()[0] - '1')
		if ok && n < len(st.Incidents) {
			return m, openURL(st.Incidents[n].URL)
		}
	}
	return m, nil
}

// setStatuses replaces the statuses, worst first, keeping the selection on the same page.
func (m *Model) setStatuses(statuses []source.Status) {
	sorted := worstFirst(statuses)
	m.statuses = sorted
	m.cursor = 0
	for i, s := range sorted {
		if s.ID == m.selected {
			m.cursor = i
		}
	}
	m.move(m.cursor)
}

// worstFirst returns a copy of statuses ordered worst first, then by name.
func worstFirst(statuses []source.Status) []source.Status {
	sorted := append([]source.Status(nil), statuses...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.Indicator.Rank() != b.Indicator.Rank() {
			return a.Indicator.Rank() < b.Indicator.Rank()
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return sorted
}

func (m *Model) move(to int) {
	if len(m.statuses) == 0 {
		return
	}
	to = max(0, min(to, len(m.statuses)-1))
	if m.statuses[to].ID != m.selected {
		m.scroll = 0
	}
	m.cursor = to
	m.selected = m.statuses[to].ID
	m.clampScroll()
}

func (m Model) current() (source.Status, bool) {
	if m.cursor < len(m.statuses) {
		return m.statuses[m.cursor], true
	}
	return source.Status{}, false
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
	issues, failed, severe := 0, 0, false
	for _, s := range m.statuses {
		switch s.Indicator {
		case source.None:
		case source.Unknown:
			failed++
		case source.Major, source.Critical:
			severe = true
			issues++
		default:
			issues++
		}
	}
	switch {
	case issues > 0:
		text := fmt.Sprintf("%d issue%s", issues, plural(issues))
		if severe {
			return text, m.styles.critical
		}
		return text, m.styles.minor
	case failed > 0:
		return fmt.Sprintf("%d unreachable", failed), m.styles.unknown
	default:
		return "All operational", m.styles.ok
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
