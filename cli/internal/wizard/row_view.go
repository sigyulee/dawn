package wizard

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m model) rowLines(row formRow) []string {
	styles := m.styles()
	switch row.kind {
	case rowSection:
		return []string{styles.section.Render("— " + row.text)}
	case rowNotice:
		if row.path {
			return styleLines(wrapPath(row.text, m.formWidth()), styles.error)
		}
		return renderWrapped(row.text, m.formWidth(), styles.error)
	case rowField:
		return m.fieldLines(row.id, row.id == m.fields()[m.focus])
	default:
		return []string{""}
	}
}

func (m model) fieldLines(id string, focused bool) []string {
	styles := m.styles()
	marker, style := "  ", lipgloss.NewStyle()
	if focused {
		marker, style = "› ", styles.focus
	}
	if id == m.editing {
		marker = "» "
	}
	if m.errors[id] != "" {
		marker, style = "! ", styles.error
	}
	if input, ok := m.inputs[id]; ok {
		label := lipgloss.NewStyle().Width(labelWidth).MaxWidth(labelWidth).Render(m.label(id))
		prefix := style.Render(marker + label)
		if id == m.editing {
			value, _ := renderInput(input, styles.muted)
			return []string{prefix + value}
		}
		value := visibleInputValue(input)
		if value == "" {
			return []string{prefix + styles.muted.Render("…")}
		}
		valueWidth := max(1, m.formWidth()-2-labelWidth)
		wrapped := m.wrapFieldValue(id, value, valueWidth)
		lines := make([]string, 0, len(wrapped))
		lines = append(lines, prefix+wrapped[0])
		indent := strings.Repeat(" ", 2+labelWidth)
		for _, continuation := range wrapped[1:] {
			lines = append(lines, indent+continuation)
		}
		return lines
	}
	return []string{m.controlLine(id, marker, style)}
}

func visibleInputValue(input textinput.Model) string {
	value := input.Value()
	if input.EchoMode == textinput.EchoPassword {
		return strings.Repeat("•", len([]rune(value)))
	}
	return value
}

func (m model) controlLine(id, marker string, style lipgloss.Style) string {
	styles := m.styles()
	focused := id == m.fields()[m.focus]
	value := m.label(id)
	switch id {
	case "auth":
		label := lipgloss.NewStyle().Width(labelWidth).MaxWidth(labelWidth).Render("인증 방식")
		return style.Render(marker+label) + "‹ " + m.authLabel() + " ›"
	case "failfast":
		value = "[ ] 첫 실패에서 중단"
		if m.draft.FailFast {
			value = "[x] 첫 실패에서 중단"
		}
	case "execution":
		label := lipgloss.NewStyle().Width(labelWidth).MaxWidth(labelWidth).Render("실행 모드")
		return style.Render(marker+label) + "‹ " + m.draft.ExecutionMode + " ›"
	case "target":
		label := lipgloss.NewStyle().Width(labelWidth).MaxWidth(labelWidth).Render("대상 플랫폼")
		return style.Render(marker+label) + "‹ " + string(m.draft.TargetPlatform) + " ›"
	case "profile":
		label := lipgloss.NewStyle().Width(labelWidth).MaxWidth(labelWidth).Render("실행 프로필")
		return style.Render(marker+label) + "‹ " + m.draft.ExecutionProfile + " ›"
	case "prepare":
		value = "[ 준비하기 ]"
		if m.checkingPaths {
			value = "[ 경로 확인 중 ]"
		} else if m.preparing {
			value = "[ 준비 다시 시작 ]"
		} else if m.prepError != "" {
			value = "[ 준비 다시 시도 ]"
		}
	case "start":
		value = "[ 실행 시작 ]"
		if !m.ready {
			value = "[ 실행 시작 · 준비 필요 ]"
		}
	case "cancel":
		value = "[ 취소 ]"
	case "confirm":
		return m.confirmationView()
	}
	if focused && (id == "prepare" || id == "start" || id == "cancel") {
		return marker + styles.button.Render(value)
	}
	return style.Render(marker + value)
}

func (m model) confirmationView() string {
	styles := m.styles()
	createLabel := "[ 폴더 만들기 ]"
	if m.confirmation.creating {
		createLabel = "[ 만드는 중… ]"
	} else if m.confirmation.err != "" {
		createLabel = "[ 다시 시도 ]"
	}
	editLabel := "[ 경로 수정 ]"
	if m.confirmation.selected == 0 {
		createLabel = styles.button.Render(createLabel)
	} else {
		editLabel = styles.button.Render(editLabel)
	}
	return "› " + createLabel + "  " + editLabel
}

func wrapText(value string, width int) []string {
	wrapped := ansi.Wrap(value, max(1, width), "/\\.,:")
	lines := strings.Split(wrapped, "\n")
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func (m model) wrapFieldValue(id, value string, width int) []string {
	if mode, ok := m.pickerMode(id); ok && isFilesystemPickerMode(mode) {
		return wrapPath(value, width)
	}
	return wrapText(value, width)
}

func wrapPath(value string, width int) []string {
	width = max(1, width)
	if lipgloss.Width(value) <= width {
		return []string{value}
	}
	tokens := splitPathTokens(value)
	lines := make([]string, 0, len(tokens))
	current := ""
	for _, token := range tokens {
		if lipgloss.Width(token) > width {
			if current != "" {
				lines = append(lines, current)
				current = ""
			}
			parts := strings.Split(ansi.Hardwrap(token, width, true), "\n")
			lines = append(lines, parts[:len(parts)-1]...)
			current = parts[len(parts)-1]
			continue
		}
		if current != "" && lipgloss.Width(current)+lipgloss.Width(token) > width {
			lines = append(lines, current)
			current = token
			continue
		}
		current += token
	}
	if current != "" || len(lines) == 0 {
		lines = append(lines, current)
	}
	return lines
}

func splitPathTokens(value string) []string {
	tokens := make([]string, 0, strings.Count(value, "/")+strings.Count(value, "\\")+1)
	start := 0
	for index, character := range value {
		if character == '/' || character == '\\' {
			tokens = append(tokens, value[start:index+1])
			start = index + 1
		}
	}
	if start < len(value) {
		tokens = append(tokens, value[start:])
	}
	return tokens
}

func styleLines(lines []string, style lipgloss.Style) []string {
	for index, line := range lines {
		lines[index] = style.Render(line)
	}
	return lines
}

func renderWrapped(value string, width int, style lipgloss.Style) []string {
	return styleLines(wrapText(value, width), style)
}
