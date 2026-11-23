package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// theme son los estilos del panel. La paleta sigue la de claudeops-tui
// (Fran): colores adaptativos para que se lea igual con fondo claro u oscuro.
type theme struct {
	accent, accent2, muted, ok, warn, err, onAccent color.Color

	brand, heading, dim, okText, warnText, errText lipgloss.Style
	tabOn, tabOff, selected, card, keyName         lipgloss.Style
}

func newTheme(dark bool) theme {
	ld := lipgloss.LightDark(dark)
	t := theme{
		accent:   ld(lipgloss.Color("#0057d8"), lipgloss.Color("#7aa2f7")),
		accent2:  ld(lipgloss.Color("#0f766e"), lipgloss.Color("#5fd7d7")),
		muted:    ld(lipgloss.Color("#6b7280"), lipgloss.Color("#8a8f98")),
		ok:       ld(lipgloss.Color("#0f8a3c"), lipgloss.Color("#7bd88f")),
		warn:     ld(lipgloss.Color("#b45309"), lipgloss.Color("#e5c07b")),
		err:      ld(lipgloss.Color("#c0392b"), lipgloss.Color("#f7768e")),
		onAccent: ld(lipgloss.Color("#ffffff"), lipgloss.Color("#11121a")),
	}
	t.brand = lipgloss.NewStyle().Bold(true).Foreground(t.accent)
	t.heading = lipgloss.NewStyle().Bold(true).Foreground(t.accent2)
	t.dim = lipgloss.NewStyle().Foreground(t.muted)
	t.okText = lipgloss.NewStyle().Foreground(t.ok)
	t.warnText = lipgloss.NewStyle().Bold(true).Foreground(t.warn)
	t.errText = lipgloss.NewStyle().Bold(true).Foreground(t.err)
	t.tabOn = lipgloss.NewStyle().Bold(true).Foreground(t.onAccent).Background(t.accent).Padding(0, 1)
	t.tabOff = lipgloss.NewStyle().Foreground(t.muted).Padding(0, 1)
	t.selected = lipgloss.NewStyle().Bold(true).Foreground(t.onAccent).Background(t.accent)
	t.card = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(t.muted).Padding(0, 1)
	t.keyName = lipgloss.NewStyle().Bold(true).Foreground(t.accent2)
	return t
}
