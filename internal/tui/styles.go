package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/byitkc/saastatus/internal/source"
)

// styles is the palette for a dark or light terminal background.
type styles struct {
	dark bool

	pink, purple, cyan color.Color
	text, muted, faint color.Color
	selectedBg         color.Color

	ok, minor, major, critical, maintenance, unknown color.Color
	star                                             color.Color

	title    []color.Color
	panel    lipgloss.Style
	heading  lipgloss.Style
	name     lipgloss.Style
	mutedTxt lipgloss.Style
	link     lipgloss.Style
	key      lipgloss.Style
}

func newStyles(dark bool) styles {
	ld := lipgloss.LightDark(dark)
	s := styles{
		dark:        dark,
		pink:        ld(lipgloss.Color("#D6338A"), lipgloss.Color("#FF6AC1")),
		purple:      ld(lipgloss.Color("#7B4FD6"), lipgloss.Color("#BD93F9")),
		cyan:        ld(lipgloss.Color("#0A8FA8"), lipgloss.Color("#8BE9FD")),
		text:        ld(lipgloss.Color("#2A2A3A"), lipgloss.Color("#E6E6F0")),
		muted:       ld(lipgloss.Color("#6B6F80"), lipgloss.Color("#9399B2")),
		faint:       ld(lipgloss.Color("#B4B8C8"), lipgloss.Color("#45475A")),
		selectedBg:  ld(lipgloss.Color("#EDE7FF"), lipgloss.Color("#2E2A47")),
		ok:          ld(lipgloss.Color("#1A9A3A"), lipgloss.Color("#50FA7B")),
		minor:       ld(lipgloss.Color("#A68A00"), lipgloss.Color("#F1FA8C")),
		major:       ld(lipgloss.Color("#C45E00"), lipgloss.Color("#FFB86C")),
		critical:    ld(lipgloss.Color("#D01B1B"), lipgloss.Color("#FF5555")),
		maintenance: ld(lipgloss.Color("#2F5FD0"), lipgloss.Color("#82AAFF")),
		unknown:     ld(lipgloss.Color("#8A8FA3"), lipgloss.Color("#6C7086")),
		star:        ld(lipgloss.Color("#C28A00"), lipgloss.Color("#FFD866")),
	}
	s.title = []color.Color{s.pink, s.purple, s.cyan}
	s.panel = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(s.purple).Padding(0, 1)
	s.heading = lipgloss.NewStyle().Foreground(s.pink).Bold(true)
	s.name = lipgloss.NewStyle().Foreground(s.text)
	s.mutedTxt = lipgloss.NewStyle().Foreground(s.muted)
	s.link = lipgloss.NewStyle().Foreground(s.cyan).Underline(true)
	s.key = lipgloss.NewStyle().Foreground(s.purple).Bold(true)
	return s
}

// tone is the colour for a status; a page still waiting on its first check is muted.
func (s styles) tone(st source.Status) color.Color {
	switch st.Indicator {
	case source.None:
		return s.ok
	case source.Minor:
		return s.minor
	case source.Major:
		return s.major
	case source.Critical:
		return s.critical
	case source.Maintenance:
		return s.maintenance
	default:
		if st.Error != "" {
			return s.critical
		}
		return s.unknown
	}
}

// label is the short status word shown in the list.
func label(st source.Status) string {
	if st.Indicator == source.Unknown && st.Error == "" {
		return "Checking"
	}
	return st.Indicator.Label()
}

// dot is the glyph in front of a status.
func dot(st source.Status) string {
	switch st.Indicator {
	case source.None:
		return "●"
	case source.Maintenance:
		return "◆"
	case source.Unknown:
		if st.Error != "" {
			return "✗"
		}
		return "○"
	default:
		return "▲"
	}
}

// gradient colours each rune of text along the title colours.
func (s styles) gradient(text string) string {
	runes := []rune(text)
	colors := lipgloss.Blend1D(len(runes), s.title...)
	var b strings.Builder
	for i, r := range runes {
		b.WriteString(lipgloss.NewStyle().Foreground(colors[i]).Bold(true).Render(string(r)))
	}
	return b.String()
}

// badge renders text as a filled pill in c.
func (s styles) badge(text string, c color.Color) string {
	fg := lipgloss.Color("#1E1E2E")
	if !s.dark {
		fg = lipgloss.Color("#FFFFFF")
	}
	return lipgloss.NewStyle().Background(c).Foreground(fg).Bold(true).Padding(0, 1).Render(text)
}
