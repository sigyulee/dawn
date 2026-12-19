package wizard

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m model) pickerView(view tea.View) tea.View {
	styles := m.styles()
	lines := m.pickerHeaderLines()
	layout := m.buildPickerLayout()
	bodyHeight := m.pickerBodyHeight()
	offset := m.pickerScrollOffset(layout, bodyHeight)
	messageLines := []string(nil)
	switch {
	case m.picker.loading:
		message := "… 폴더를 읽는 중"
		if m.picker.mode == pickerDockerContext {
			message = "… Docker 컨텍스트를 읽는 중"
		} else if m.picker.packPath != "" {
			message = "… 선택 팩 메타데이터를 검사하는 중"
		}
		messageLines = []string{styles.focus.Render(message)}
	case m.picker.err != "":
		messageLines = renderWrapped("! "+m.picker.err, max(1, m.width-4), styles.error)
	case len(m.picker.entries) == 0:
		messageLines = []string{styles.muted.Render("선택할 수 있는 항목이 없습니다.")}
	}
	selected := max(0, min(m.picker.selected, len(m.picker.entries)-1))
	viewportEnd := offset + bodyHeight
	for bodyRow := 0; bodyRow < bodyHeight; bodyRow++ {
		line := ""
		if len(messageLines) > 0 {
			if bodyRow < len(messageLines) {
				line = messageLines[bodyRow]
			}
		} else if entry, innerLine, ok := layout.entryAtY(offset + bodyRow); ok {
			entryStart := layout.virtualY(entry)
			entryEnd := entryStart + layout.entryHeight(entry)
			if entry == selected || (entryStart >= offset && entryEnd <= viewportEnd) {
				line = layout.lines[entry][innerLine]
			}
		}
		lines = append(lines, "  "+line)
	}
	lines = append(lines, m.pickerFooterLines(layout, offset, bodyHeight)...)
	view.SetContent(strings.Join(lines[:min(len(lines), m.height)], "\n"))
	return view
}
