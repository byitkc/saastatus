package tui

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/byitkc/saastatus/internal/source"
	"github.com/byitkc/saastatus/internal/state"
)

// PrintReport writes statuses as a coloured plain-text report for --once, in the TUI's sections:
// starred first, then by status, with the operational section folded onto one line. Hidden
// incidents are left out and counted.
func PrintReport(w io.Writer, statuses []source.Status, stars, hidden *state.Set, dark bool) error {
	s := newStyles(dark)
	statuses = order(statuses, stars.Has)
	nameW := 0
	for _, st := range statuses {
		nameW = max(nameW, lipgloss.Width(st.Name))
	}
	var b strings.Builder
	for i, sec := range sections(statuses, stars.Has) {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%s %s\n",
			lipgloss.NewStyle().Foreground(s.groupTone(sec.group)).Bold(true).Render(sec.group.title()),
			s.mutedTxt.Render(fmt.Sprint(sec.end-sec.start)))
		if sec.group == groupOperational {
			names := make([]string, 0, sec.end-sec.start)
			for _, st := range statuses[sec.start:sec.end] {
				names = append(names, st.Name)
			}
			fmt.Fprintf(&b, "%s %s\n", lipgloss.NewStyle().Foreground(s.ok).Render("●"), s.mutedTxt.Render(strings.Join(names, ", ")))
			continue
		}
		for _, st := range statuses[sec.start:sec.end] {
			printStatus(&b, s, st, hidden, nameW)
		}
	}
	_, err := lipgloss.Fprint(w, b.String())
	return err
}

func printStatus(b *strings.Builder, s styles, st source.Status, hidden *state.Set, nameW int) {
	tone := lipgloss.NewStyle().Foreground(s.tone(st)).Bold(true)
	detail := st.Description
	if st.Error != "" {
		detail = lipgloss.NewStyle().Foreground(s.critical).Render(st.Error)
	}
	fmt.Fprintf(b, "%s %s %s %s\n",
		tone.Render(dot(st)),
		s.name.Bold(true).Width(nameW).Render(st.Name),
		tone.Width(labelWidth).Render(label(st)),
		detail)
	hiddenN := 0
	for _, inc := range st.Incidents {
		if hidden.Has(incidentKey(st, inc)) {
			hiddenN++
			continue
		}
		fmt.Fprintf(b, "    %s %s\n", s.key.Render("›"), lipgloss.NewStyle().Foreground(s.cyan).Render(inc.Name))
	}
	if hiddenN > 0 {
		fmt.Fprintf(b, "    %s\n", s.mutedTxt.Render(fmt.Sprintf("%d hidden incident%s", hiddenN, plural(hiddenN))))
	}
	if n := len(st.Components); n > 0 {
		names := make([]string, 0, min(n, 5))
		for _, c := range st.Components[:min(n, 5)] {
			names = append(names, c.Name)
		}
		more := ""
		if n > 5 {
			more = fmt.Sprintf(" +%d more", n-5)
		}
		fmt.Fprintf(b, "    %s\n", s.mutedTxt.Render("Affected: "+strings.Join(names, ", ")+more))
	}
	if st.Hidden > 0 {
		fmt.Fprintf(b, "    %s\n", s.mutedTxt.Render(fmt.Sprintf("Hidden by components filter: %d", st.Hidden)))
	}
}
