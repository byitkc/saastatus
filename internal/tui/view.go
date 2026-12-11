package tui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/charmbracelet/x/ansi"
)

const (
	wideMinWidth = 84
	labelWidth   = len("Maintenance")
	minWidth     = 40
	minHeight    = 10
)

// layout is the outer size of the list and details panels.
type layout struct {
	wide             bool
	listW, listH     int
	detailW, detailH int
}

func (m Model) helpView() string { return m.help.View(keys) }

func (m Model) layout() layout {
	body := max(0, m.height-2-lipgloss.Height(m.helpView())) // header and status line
	if m.width >= wideMinWidth {
		listW := max(34, min(m.width*2/5, 54))
		return layout{wide: true, listW: listW, listH: body, detailW: m.width - listW, detailH: body}
	}
	// Stacked: the list takes what its rows need, up to half the height.
	listH := min(len(m.statuses)+3, max(5, body/2))
	return layout{listW: m.width, listH: listH, detailW: m.width, detailH: body - listH}
}

// listRows is how many rows fit in the list panel: borders and the heading take three lines.
func (m Model) listRows() int { return max(1, m.layout().listH-3) }

// detailHeight is the number of lines the details panel shows.
func (m Model) detailHeight() int { return max(1, m.layout().detailH-2) }

func (m Model) detailWidth() int { return max(1, m.layout().detailW-4) }

// clampScroll keeps the list cursor and the details scroll position within view.
func (m *Model) clampScroll() {
	rows := m.listRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	m.offset = max(0, min(m.offset, len(m.statuses)-rows))
	lines := 0
	if st, ok := m.current(); ok {
		lines = len(m.detailLines(st, m.detailWidth()))
	}
	m.scroll = max(0, min(m.scroll, lines-m.detailHeight()))
}

func (m Model) View() tea.View {
	text, _ := m.summary()
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "saastatus · " + text
	return v
}

func (m Model) render() string {
	if m.width == 0 {
		return ""
	}
	if m.width < minWidth || m.height < minHeight {
		return m.styles.mutedTxt.Width(m.width).Render(fmt.Sprintf("saastatus needs at least %d×%d; this terminal is %d×%d.", minWidth, minHeight, m.width, m.height))
	}
	l := m.layout()
	list := m.listPanel(l.listW, l.listH)
	details := m.detailPanel(l.detailW, l.detailH)
	body := lipgloss.JoinVertical(lipgloss.Left, list, details)
	if l.wide {
		body = lipgloss.JoinHorizontal(lipgloss.Top, list, details)
	}
	return lipgloss.JoinVertical(lipgloss.Left, m.header(), body, m.statusLine(), m.helpView())
}

func (m Model) header() string {
	text, c := m.summary()
	title := " " + m.styles.gradient("☁  saastatus") + m.styles.mutedTxt.Render("  status pages at a glance")
	pill := m.styles.badge(text, c)
	gap := m.width - lipgloss.Width(title) - lipgloss.Width(pill) - 1
	if gap < 1 {
		return ansi.Truncate(title, m.width, "…")
	}
	return title + strings.Repeat(" ", gap) + pill
}

func (m Model) listPanel(w, h int) string {
	inner := w - 4
	heading := m.styles.heading.Render("SERVICES") + m.styles.mutedTxt.Render(fmt.Sprintf(" %d", len(m.statuses)))
	lines := []string{heading}
	rows := m.listRows()
	end := min(len(m.statuses), m.offset+rows)
	for i := m.offset; i < end; i++ {
		lines = append(lines, m.row(m.statuses[i], inner, i == m.cursor))
	}
	if len(m.statuses) == 0 {
		lines = append(lines, m.styles.mutedTxt.Render("Add sources to your config file."))
	}
	return m.styles.panel.Width(w).Height(h).Render(strings.Join(lines, "\n"))
}

func (m Model) row(st source.Status, w int, selected bool) string {
	style := func(s lipgloss.Style) lipgloss.Style {
		if selected {
			return s.Background(m.styles.selectedBg)
		}
		return s
	}
	tone := m.styles.tone(st)
	bar := style(lipgloss.NewStyle()).Render(" ")
	if selected {
		bar = style(lipgloss.NewStyle().Foreground(m.styles.pink)).Render("▌")
	}
	glyph := style(lipgloss.NewStyle().Foreground(tone)).Render(dot(st) + " ")
	nameW := w - 3
	lbl := ""
	if w >= 26 {
		nameW -= labelWidth + 1
		lbl = style(lipgloss.NewStyle().Foreground(tone).Bold(true)).
			Width(labelWidth + 1).Align(lipgloss.Right).Render(label(st))
	}
	nameStyle := m.styles.name
	if selected {
		nameStyle = nameStyle.Bold(true)
	}
	name := style(nameStyle).Width(nameW).Render(ansi.Truncate(st.Name, nameW, "…"))
	return bar + glyph + name + lbl
}

func (m Model) detailPanel(w, h int) string {
	panel := m.styles.panel.Width(w).Height(h)
	st, ok := m.current()
	if !ok {
		return panel.Render(m.styles.mutedTxt.Render("Nothing selected."))
	}
	panel = panel.BorderForeground(m.styles.tone(st))
	lines := m.detailLines(st, w-4)
	view := m.detailHeight()
	from := min(m.scroll, max(0, len(lines)-view))
	visible := lines[from:min(len(lines), from+view)]
	if from+view < len(lines) {
		visible[len(visible)-1] = m.styles.mutedTxt.Render(fmt.Sprintf("↓ %d more lines (pgdn)", len(lines)-from-view+1))
	}
	return panel.Render(strings.Join(visible, "\n"))
}

// detailLines renders a status's details, wrapped to w.
func (m Model) detailLines(st source.Status, w int) []string {
	s := m.styles
	tone := s.tone(st)
	var lines []string
	add := func(text string) { lines = append(lines, strings.Split(text, "\n")...) }
	wrap := func(style lipgloss.Style, indent int, text string) {
		add(style.Width(w).PaddingLeft(indent).Render(text))
	}

	add(lipgloss.NewStyle().Foreground(tone).Bold(true).Render(dot(st)+" ") +
		lipgloss.NewStyle().Foreground(s.text).Bold(true).Render(ansi.Truncate(st.Name, w-2, "…")))
	add(s.link.Render(ansi.Truncate(st.PageURL, w, "…")))
	add("")

	switch {
	case st.Error != "":
		add(s.badge("ERROR", s.critical))
		wrap(lipgloss.NewStyle().Foreground(s.critical), 0, st.Error)
		return lines
	case st.Indicator == source.Unknown:
		add(m.spinner.View() + s.mutedTxt.Render(" Checking…"))
		return lines
	}

	headline := s.badge(strings.ToUpper(st.Indicator.Label()), tone)
	if st.Description != "" {
		headline += " " + lipgloss.NewStyle().Foreground(s.text).Render(st.Description)
	}
	wrap(lipgloss.NewStyle(), 0, headline)

	if len(st.Incidents) > 0 {
		add("")
		add(s.heading.Render("INCIDENTS") + s.mutedTxt.Render(fmt.Sprintf(" %d", len(st.Incidents))))
		for i, inc := range st.Incidents {
			marker := "   "
			if i < 9 {
				marker = s.key.Render(fmt.Sprintf("%d", i+1)) + s.mutedTxt.Render(" ›")
			}
			name := lipgloss.NewStyle().Foreground(s.cyan).Width(w - 4).Render(inc.Name)
			add(lipgloss.JoinHorizontal(lipgloss.Top, marker+" ", name))
			var meta []string
			for _, part := range []string{humanize(inc.Status), humanize(inc.Impact)} {
				if part != "" && part != string(source.None) {
					meta = append(meta, part)
				}
			}
			if !inc.UpdatedAt.IsZero() {
				meta = append(meta, "updated "+ago(m.now.Sub(inc.UpdatedAt)))
			}
			if len(meta) > 0 {
				wrap(s.mutedTxt, 4, strings.Join(meta, " · "))
			}
		}
	}

	if len(st.Components) > 0 {
		add("")
		add(s.heading.Render("AFFECTED COMPONENTS") + s.mutedTxt.Render(fmt.Sprintf(" %d", len(st.Components))))
		for _, c := range st.Components {
			status := humanize(c.Status)
			name := ansi.Truncate(c.Name, max(4, w-4-lipgloss.Width(status)), "…")
			add(lipgloss.NewStyle().Foreground(m.componentTone(c.Status)).Render("• ") +
				lipgloss.NewStyle().Foreground(s.text).Render(name) + " " +
				lipgloss.NewStyle().Foreground(m.componentTone(c.Status)).Render(status))
		}
	}

	if st.Indicator == source.None && len(st.Incidents) == 0 && len(st.Components) == 0 {
		add("")
		wrap(lipgloss.NewStyle().Foreground(s.ok), 0, "✨ All systems go. Nothing to report.")
	}
	return lines
}

// componentTone colours a component status as Statuspage and Status.io word them.
func (m Model) componentTone(status string) color.Color {
	switch s := strings.ToLower(status); {
	case strings.Contains(s, "major"), strings.Contains(s, "disruption"), strings.Contains(s, "outage") && !strings.Contains(s, "partial"):
		return m.styles.critical
	case strings.Contains(s, "partial"):
		return m.styles.major
	case strings.Contains(s, "maintenance"):
		return m.styles.maintenance
	default:
		return m.styles.minor
	}
}

func (m Model) statusLine() string {
	var left string
	switch {
	case m.polling:
		left = m.spinner.View() + m.styles.mutedTxt.Render(fmt.Sprintf(" checking %d page%s…", len(m.cfg.Sources), plural(len(m.cfg.Sources))))
	case m.polled:
		left = m.styles.mutedTxt.Render(fmt.Sprintf(" checked %s · next in %s",
			ago(m.now.Sub(m.polledAt)), until(m.nextAt.Sub(m.now))))
	}
	if m.warning == "" {
		return left
	}
	room := m.width - lipgloss.Width(left) - 3
	if room < 10 {
		return left
	}
	warn := lipgloss.NewStyle().Foreground(m.styles.major).Render(ansi.Truncate("⚠ "+m.warning, room, "…"))
	return left + strings.Repeat(" ", max(1, m.width-lipgloss.Width(left)-lipgloss.Width(warn))) + warn
}

// humanize turns "partial_outage" into "partial outage".
func humanize(s string) string { return strings.ReplaceAll(s, "_", " ") }

func ago(d time.Duration) string {
	switch {
	case d < 5*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func until(d time.Duration) string {
	if d <= 0 {
		return "a moment"
	}
	return d.Round(time.Second).String()
}
