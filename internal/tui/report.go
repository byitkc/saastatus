package tui

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/byitkc/saastatus/internal/source"
)

// PrintReport writes statuses as a coloured plain-text report, worst first, for --once.
func PrintReport(w io.Writer, statuses []source.Status, dark bool) error {
	s := newStyles(dark)
	statuses = worstFirst(statuses)
	nameW := 0
	for _, st := range statuses {
		nameW = max(nameW, lipgloss.Width(st.Name))
	}
	var b strings.Builder
	for _, st := range statuses {
		tone := lipgloss.NewStyle().Foreground(s.tone(st)).Bold(true)
		detail := st.Description
		if st.Error != "" {
			detail = lipgloss.NewStyle().Foreground(s.critical).Render(st.Error)
		}
		fmt.Fprintf(&b, "%s %s %s %s\n",
			tone.Render(dot(st)),
			s.name.Bold(true).Width(nameW).Render(st.Name),
			tone.Width(labelWidth).Render(label(st)),
			detail)
		for _, inc := range st.Incidents {
			fmt.Fprintf(&b, "    %s %s\n", s.key.Render("›"), lipgloss.NewStyle().Foreground(s.cyan).Render(inc.Name))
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
			fmt.Fprintf(&b, "    %s\n", s.mutedTxt.Render("Affected: "+strings.Join(names, ", ")+more))
		}
	}
	_, err := lipgloss.Fprint(w, b.String())
	return err
}
