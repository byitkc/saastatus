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

func (m Model) helpView() string {
	k := keys
	if m.showHidden {
		k.Reveal.SetHelp("H", "leave out hidden")
	}
	if m.focus {
		return m.help.View(incidentKeys{k})
	}
	return m.help.View(k)
}

func (m Model) layout() layout {
	body := max(0, m.height-2-lipgloss.Height(m.helpView())) // header and status line
	if m.width >= wideMinWidth {
		listW := max(34, min(m.width*2/5, 54))
		return layout{wide: true, listW: listW, listH: body, detailW: m.width - listW, detailH: body}
	}
	// Stacked: the list takes what its lines need, up to half the height.
	listH := min(len(m.items)+3, max(5, body/2))
	return layout{listW: m.width, listH: listH, detailW: m.width, detailH: body - listH}
}

// listRows is how many lines fit in the list panel: borders and the heading take three.
func (m Model) listRows() int { return max(1, m.layout().listH-3) }

// detailHeight is the number of lines the details panel shows.
func (m Model) detailHeight() int { return max(1, m.layout().detailH-2) }

func (m Model) detailWidth() int { return max(1, m.layout().detailW-4) }

// clampScroll keeps the selected list line and the details scroll position within view.
func (m *Model) clampScroll() {
	rows := m.listRows()
	if m.cursor >= 0 {
		top := m.cursor
		if top > 0 && m.items[top-1].header {
			top-- // keep a section's header in view with its first row
		}
		if top < m.offset {
			m.offset = top
		}
		if m.cursor >= m.offset+rows {
			m.offset = m.cursor - rows + 1
		}
	}
	m.offset = max(0, min(m.offset, len(m.items)-rows))
	lines, _ := m.selectedLines(m.detailWidth())
	m.scroll = max(0, min(m.scroll, len(lines)-m.detailHeight()))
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
	right := m.styles.badge(text, c)
	if kinds := m.cfg.UnknownKinds; len(kinds) > 0 {
		warn := "⚠ unknown kind: "
		if len(kinds) > 1 {
			warn = "⚠ unknown kinds: "
		}
		// Shown before the pill when it fits beside the title, truncated to the room left.
		if room := m.width - lipgloss.Width(title) - lipgloss.Width(right) - 3; room >= 10 {
			warn = ansi.Truncate(warn+strings.Join(kinds, ", "), room, "…")
			right = lipgloss.NewStyle().Foreground(m.styles.major).Render(warn) + " " + right
		}
	}
	gap := m.width - lipgloss.Width(title) - lipgloss.Width(right) - 1
	if gap < 1 {
		return ansi.Truncate(title, m.width, "…")
	}
	return title + strings.Repeat(" ", gap) + right
}

func (m Model) listPanel(w, h int) string {
	inner := w - 4
	heading := m.styles.heading.Render("SERVICES") + m.styles.mutedTxt.Render(fmt.Sprintf(" %d", len(m.statuses)))
	lines := []string{heading}
	start := min(m.offset, len(m.items))
	end := min(len(m.items), start+m.listRows())
	for i := start; i < end; i++ {
		it := m.items[i]
		if it.header {
			lines = append(lines, m.sectionHeader(it, inner, i == m.cursor))
		} else {
			lines = append(lines, m.row(m.statuses[it.status], inner, i == m.cursor))
		}
	}
	if len(m.statuses) == 0 {
		lines = append(lines, m.styles.mutedTxt.Render("Add sources to your config file."))
	}
	return m.styles.panel.Width(w).Height(h).Render(strings.Join(lines, "\n"))
}

// selectable applies the selection background when selected.
func (m Model) selectable(s lipgloss.Style, selected bool) lipgloss.Style {
	if selected {
		return s.Background(m.styles.selectedBg)
	}
	return s
}

// cursorBar is the first column of a list line: a pink bar on the selected one.
func (m Model) cursorBar(selected bool) string {
	if selected {
		return m.selectable(lipgloss.NewStyle().Foreground(m.styles.pink), true).Render("▌")
	}
	return " "
}

// sectionHeader renders "TITLE n ───", with ▸/▾ on the operational section to show its fold.
func (m Model) sectionHeader(it listItem, w int, selected bool) string {
	text := it.group.icon() + " " + it.group.title()
	text += fmt.Sprintf(" %d", it.count)
	if it.group == groupOperational {
		if m.showOK {
			text += " ▾"
		} else {
			text += " ▸"
		}
	}
	title := m.selectable(lipgloss.NewStyle().Foreground(m.styles.groupTone(it.group)).Bold(true), selected).Render(text + " ")
	rule := ""
	if n := w - 1 - lipgloss.Width(text) - 1; n > 0 {
		rule = m.selectable(lipgloss.NewStyle().Foreground(m.styles.faint), selected).Render(strings.Repeat("─", n))
	}
	return m.cursorBar(selected) + title + rule
}

func (m Model) row(st source.Status, w int, selected bool) string {
	style := func(s lipgloss.Style) lipgloss.Style { return m.selectable(s, selected) }
	tone := m.styles.tone(st)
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
	// A starred page stays pinned when fully acknowledged, so it says so here; a stale page says
	// its last check failed.
	suffix := ""
	if m.Stars.Has(st.ID) && m.fullyAcked(st) {
		suffix += " " + mutedBell
	}
	if st.Stale() {
		suffix += " " + staleMark
	}
	text := ansi.Truncate(st.Name, nameW-lipgloss.Width(suffix), "…") + suffix
	name := style(nameStyle).Width(nameW).Render(text)
	return m.cursorBar(selected) + glyph + name + lbl
}

func (m Model) detailPanel(w, h int) string {
	panel := m.styles.panel.Width(w).Height(h)
	if st, ok := m.current(); m.focus {
		panel = panel.BorderForeground(m.styles.pink)
	} else if ok {
		panel = panel.BorderForeground(m.styles.tone(st))
	} else if m.selected == operationalKey {
		panel = panel.BorderForeground(m.styles.ok)
	}
	lines, _ := m.selectedLines(w - 4)
	view := m.detailHeight()
	from := min(m.scroll, max(0, len(lines)-view))
	visible := lines[from:min(len(lines), from+view)]
	if from+view < len(lines) {
		visible[len(visible)-1] = m.styles.mutedTxt.Render(fmt.Sprintf("↓ %d more lines (pgdn)", len(lines)-from-view+1))
	}
	return panel.Render(strings.Join(visible, "\n"))
}

// selectedLines renders the details of whatever is selected, wrapped to w, with the line span
// [start, end) of each shown incident.
func (m Model) selectedLines(w int) ([]string, [][2]int) {
	if st, ok := m.current(); ok {
		return m.detailLines(st, w)
	}
	if m.selected == operationalKey {
		return m.operationalLines(w), nil
	}
	return []string{m.styles.mutedTxt.Render("Nothing selected.")}, nil
}

// operationalLines lists the pages folded into the operational section.
func (m Model) operationalLines(w int) []string {
	s := m.styles
	ok := lipgloss.NewStyle().Foreground(s.ok)
	text := lipgloss.NewStyle().Foreground(s.text)
	var names []string
	for _, st := range m.statuses {
		if m.group(st) == groupOperational {
			names = append(names, ok.Render("• ")+text.Render(ansi.Truncate(st.Name, w-2, "…")))
		}
	}
	lines := []string{ok.Bold(true).Render("● ") + text.Bold(true).Render(fmt.Sprintf("%d operational", len(names)))}
	lines = append(lines, strings.Split(s.mutedTxt.Width(w).Render("Folded so trouble stands out; starred pages stay pinned above. Press c or enter to unfold."), "\n")...)
	lines = append(lines, "")
	return append(lines, names...)
}

// detailLines renders a status's details, wrapped to w, with the line span [start, end) of each
// shown incident.
func (m Model) detailLines(st source.Status, w int) ([]string, [][2]int) {
	s := m.styles
	tone := s.tone(st)
	var lines []string
	var spans [][2]int
	add := func(text string) { lines = append(lines, strings.Split(text, "\n")...) }
	wrap := func(style lipgloss.Style, indent int, text string) {
		add(style.Width(w).PaddingLeft(indent).Render(text))
	}

	title := lipgloss.NewStyle().Foreground(tone).Bold(true).Render(dot(st)+" ") +
		lipgloss.NewStyle().Foreground(s.text).Bold(true).Render(ansi.Truncate(st.Name, w-4, "…"))
	if m.Stars.Has(st.ID) {
		title += lipgloss.NewStyle().Foreground(s.star).Render(" ★")
	}
	if m.fullyAcked(st) {
		title += " " + mutedBell + s.mutedTxt.Render(" acknowledged")
	}
	add(title)
	add(s.link.Render(ansi.Truncate(st.PageURL, w, "…")))
	add("")

	switch {
	case st.Stale():
		add(s.badge("STALE", s.major))
		wrap(lipgloss.NewStyle().Foreground(s.major), 0, staleText(st, m.now))
		add("")
	case st.Error != "":
		add(s.badge("ERROR", s.critical))
		wrap(lipgloss.NewStyle().Foreground(s.critical), 0, st.Error)
		return lines, nil
	case st.Indicator == source.Unknown:
		add(m.spinner.View() + s.mutedTxt.Render(" Checking…"))
		return lines, nil
	}

	headline := s.badge(strings.ToUpper(st.Indicator.Label()), tone)
	if st.Description != "" {
		headline += " " + lipgloss.NewStyle().Foreground(s.text).Render(st.Description)
	}
	wrap(lipgloss.NewStyle(), 0, headline)

	if len(st.Incidents) > 0 {
		shown, hidden := m.shownIncidents(st)
		add("")
		add(s.heading.Render("INCIDENTS") + s.mutedTxt.Render(fmt.Sprintf(" %d", len(shown))))
		for i, inc := range shown {
			start := len(lines)
			selected := m.focus && i == m.incident
			isHidden := m.showHidden && m.Hidden.Has(incidentKey(st, inc))
			acked := m.acked(st, inc)
			num, arrow := " ", s.mutedTxt.Render("›")
			if acked {
				arrow = lipgloss.NewStyle().Foreground(s.ok).Render("✓")
			}
			if i < 9 {
				num = fmt.Sprintf("%d", i+1)
			}
			if selected {
				arrow = lipgloss.NewStyle().Foreground(s.pink).Bold(true).Render("▶")
			}
			nameStyle := lipgloss.NewStyle().Foreground(s.cyan)
			if isHidden || acked {
				nameStyle = s.mutedTxt
			}
			if selected {
				nameStyle = nameStyle.Bold(true).Background(s.selectedBg)
			}
			// Titles fit one line, except the selected incident's, which wraps in full.
			title := inc.Name
			if !selected {
				title = ansi.Truncate(title, w-4, "…")
			}
			name := nameStyle.Width(w - 4).Render(title)
			add(lipgloss.JoinHorizontal(lipgloss.Top, s.key.Render(num)+" "+arrow+" ", name))
			var meta []string
			if isHidden {
				meta = append(meta, "hidden")
			}
			if acked {
				meta = append(meta, "acknowledged")
			}
			for _, part := range []string{humanize(inc.Status), humanize(inc.Impact)} {
				if part != "" && part != string(source.None) {
					meta = append(meta, part)
				}
			}
			if !inc.UpdatedAt.IsZero() {
				meta = append(meta, "updated "+ago(m.now.Sub(inc.UpdatedAt)))
			}
			if !inc.EndsAt.IsZero() {
				meta = append(meta, "until "+clockTime(inc.EndsAt, m.now))
			}
			if len(meta) > 0 {
				wrap(s.mutedTxt, 4, strings.Join(meta, " · "))
			}
			if !inc.StartedAt.IsZero() {
				wrap(s.mutedTxt, 4, started(m.now, inc.StartedAt))
			}
			if inc.Update != "" && !isHidden && !acked {
				wrap(lipgloss.NewStyle().Foreground(s.text), 4, inc.Update)
			}
			spans = append(spans, [2]int{start, len(lines)})
		}
		if hidden > 0 {
			wrap(s.mutedTxt, 0, fmt.Sprintf("%d hidden incident%s · H shows", hidden, plural(hidden)))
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

	if len(st.Upcoming) > 0 {
		add("")
		add(s.heading.Render("UPCOMING MAINTENANCE") + s.mutedTxt.Render(fmt.Sprintf(" %d", len(st.Upcoming))))
		for _, u := range st.Upcoming {
			add(lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Foreground(s.maintenance).Render("◆ "),
				lipgloss.NewStyle().Foreground(s.text).Width(w-2).Render(u.Name)))
			wrap(s.mutedTxt, 2, upcomingWhen(u, m.now))
		}
	}

	if st.Indicator == source.None && len(st.Incidents) == 0 && len(st.Components) == 0 && len(st.Upcoming) == 0 {
		add("")
		wrap(lipgloss.NewStyle().Foreground(s.ok), 0, "✨ All systems go. Nothing to report.")
	}
	if st.Hidden > 0 {
		add("")
		wrap(s.mutedTxt, 0, fmt.Sprintf("Hidden: %d affected component%s or incident%s outside this source's components filter.",
			st.Hidden, plural(st.Hidden), plural(st.Hidden)))
	}
	return lines, spans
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
		left = m.styles.mutedTxt.Render(fmt.Sprintf(" checked %s · every %s · next in %s",
			ago(m.now.Sub(m.polledAt)), every(m.cfg.Interval), until(m.nextAt.Sub(m.now))))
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

// mutedBell marks a fully acknowledged page.
const mutedBell = "🔕"

// staleMark marks a page showing an earlier check because its last one failed.
const staleMark = "⚠"

// staleText says why a stale page shows what it does.
func staleText(st source.Status, now time.Time) string {
	from := "an earlier check"
	if !st.ReadAt.IsZero() {
		from = "the check from " + ago(now.Sub(st.ReadAt))
	}
	return fmt.Sprintf("The last check failed (%s); showing %s. Unreachable after %d failed checks in a row (%d so far).",
		st.Error, from, source.MaxFailures, st.Failures)
}

// upcomingWhen words an upcoming maintenance's window: "Mon 07:00 – 11:00 · in 17h".
func upcomingWhen(u source.Incident, now time.Time) string {
	when := clockTime(u.StartedAt, now)
	if !u.EndsAt.IsZero() {
		when += " – " + clockTime(u.EndsAt, u.StartedAt)
	}
	if d := u.StartedAt.Sub(now); d > 0 {
		when += " · in " + span(d)
	} else {
		when += " · due " + ago(-d)
	}
	return when
}

// clockTime is t in local time: just the time when it falls on ref's day, else with the weekday.
func clockTime(t, ref time.Time) string {
	t, ref = t.Local(), ref.Local()
	if t.YearDay() == ref.YearDay() && t.Year() == ref.Year() {
		return t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}

// humanize turns "partial_outage" into "partial outage".
func humanize(s string) string { return strings.ReplaceAll(s, "_", " ") }

func ago(d time.Duration) string {
	if d < 5*time.Second {
		return "just now"
	}
	return span(d) + " ago"
}

// span words a duration in its largest whole unit: 42s, 5m, 17h, 3d.
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// started words an incident's start in now's time zone: "started 2026-12-13 15:29 (17h ago)".
func started(now, t time.Time) string {
	return "started " + t.In(now.Location()).Format("2006-01-02 15:04") + " (" + ago(now.Sub(t)) + ")"
}

// every words an interval: 5m, 2m30s.
func every(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		return s[:len(s)-2]
	}
	return s
}

func until(d time.Duration) string {
	if d <= 0 {
		return "a moment"
	}
	return d.Round(time.Second).String()
}
