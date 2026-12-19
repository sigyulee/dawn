package missioncontrol

import "strings"

func (m *model) compactDetails() bool {
	width, height := m.screenDimensions()
	return width < 110 || height < 32
}

func (m *model) renderCompactDetails(width, height int) string {
	inst := m.selectedInstance()
	if inst == nil || height < 1 {
		return ""
	}
	identity := truncateText(displayInstanceLabel(inst.Instance), width)
	if inst.Instance.Case.SuiteName != "" {
		identity = truncateText(displayText(inst.Instance.Case.SuiteName)+" / "+displayInstanceLabel(inst.Instance), width)
	}
	state := "State  " + string(m.selectedState) + "  · " + simplifiedStateLabelForInstanceState(inst.Instance.State)
	lines := []string{headerTitleStyle.Render(identity), truncateText(state, width), renderSectionHeader("Logs", width)}
	if height > 3 {
		m.logViewport.Width, m.logViewport.Height = width, height-3
		m.refreshLogViewportContent(width)
		lines = append(lines, m.logViewport.View())
	}
	return strings.Join(lines[:minInt(len(lines), height)], "\n")
}
