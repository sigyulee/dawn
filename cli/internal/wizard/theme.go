package wizard

import "charm.land/lipgloss/v2"

type semanticStyles struct {
	title   lipgloss.Style
	focus   lipgloss.Style
	muted   lipgloss.Style
	error   lipgloss.Style
	ready   lipgloss.Style
	section lipgloss.Style
	button  lipgloss.Style
}

func stylesForBackground(dark bool) semanticStyles {
	adaptive := lipgloss.LightDark(dark)
	accent := adaptive(lipgloss.Color("130"), lipgloss.Color("214"))
	focus := adaptive(lipgloss.Color("25"), lipgloss.Color("69"))
	muted := adaptive(lipgloss.Color("242"), lipgloss.Color("245"))
	danger := adaptive(lipgloss.Color("160"), lipgloss.Color("203"))
	success := adaptive(lipgloss.Color("28"), lipgloss.Color("42"))
	surface := adaptive(lipgloss.Color("254"), lipgloss.Color("236"))
	return semanticStyles{
		title:   lipgloss.NewStyle().Bold(true).Foreground(accent),
		focus:   lipgloss.NewStyle().Bold(true).Foreground(focus),
		muted:   lipgloss.NewStyle().Foreground(muted),
		error:   lipgloss.NewStyle().Foreground(danger),
		ready:   lipgloss.NewStyle().Foreground(success),
		section: lipgloss.NewStyle().Bold(true).Foreground(muted),
		button:  lipgloss.NewStyle().Bold(true).Foreground(focus).Background(surface),
	}
}

func (m model) styles() semanticStyles {
	return stylesForBackground(m.darkBackground)
}
