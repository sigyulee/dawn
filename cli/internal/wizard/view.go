package wizard

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m model) View() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	if m.started || m.cancelled {
		return view
	}
	if m.detail != nil {
		return m.detailView(view)
	}
	if m.picker.open {
		return m.pickerView(view)
	}

	styles := m.styles()
	lines := []string{
		"",
		"  " + styles.title.Render("DAWN") + "  " + styles.muted.Render("평가 실행 설정"),
		"  한 페이지에서 설정을 검토하고, 준비한 뒤 실행합니다.",
		"",
	}
	layout := m.formLayout()
	offset := m.scrollOffset()
	focusRow := layout.rowForField(m.fields()[m.focus])
	viewportEnd := offset + m.formHeight()
	for bodyRow := 0; bodyRow < m.formHeight(); bodyRow++ {
		visualY := offset + bodyRow
		line := ""
		row, innerLine, ok := layout.rowAtY(visualY)
		if ok {
			rowStart := layout.virtualY(row)
			rowEnd := rowStart + layout.rowHeight(row)
			if row == focusRow || (rowStart >= offset && rowEnd <= viewportEnd) {
				line = layout.lines[row][innerLine]
			}
			logical := layout.rows[row]
			if logical.kind == rowField && logical.id == m.editing && innerLine == 0 {
				if input, exists := m.inputs[logical.id]; exists {
					_, cursor := renderInput(input, styles.muted)
					if cursor != nil {
						cursor.Position.X += 2 + 2 + labelWidth
						cursor.Position.Y = bodyStartRow + bodyRow
						view.Cursor = cursor
					}
				}
			}
		}
		lines = append(lines, "  "+line)
	}
	lines = append(lines, m.footerLines(layout, offset)...)
	view.SetContent(strings.Join(lines[:min(len(lines), m.height)], "\n"))
	return view
}

func renderInput(input textinput.Model, placeholderStyle lipgloss.Style) (string, *tea.Cursor) {
	value := input.Value()
	position := min(input.Position(), len([]rune(value)))
	runes := []rune(value)
	if input.EchoMode == textinput.EchoPassword {
		value = strings.Repeat("•", len(runes))
		runes = []rune(value)
	}
	column := lipgloss.Width(string(runes[:position]))
	width := max(1, input.Width())
	left := max(0, column-width+1)
	cursorColumn := column - left
	text := ansi.Cut(value, left, left+width)
	if left > 0 {
		if width == 1 {
			text, cursorColumn = "…", 0
		} else {
			contentWidth := width - 1
			left = max(0, column-contentWidth+1)
			text = "…" + ansi.Cut(value, left, left+contentWidth)
			cursorColumn = 1 + column - left
		}
	}
	if value == "" {
		text = placeholderStyle.Render("…")
	}
	cursor := input.Cursor()
	if cursor != nil {
		cursor.Position.X = max(0, min(cursorColumn, width-1))
	}
	return text, cursor
}
