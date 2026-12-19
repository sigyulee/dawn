package wizard

import (
	"fmt"
	"sort"

	tea "charm.land/bubbletea/v2"
)

type pickerLayout struct {
	lines      [][]string
	prefixSums []int
}

func (m model) buildPickerLayout() pickerLayout {
	layout := pickerLayout{
		lines:      make([][]string, 0, len(m.picker.entries)),
		prefixSums: make([]int, 1, len(m.picker.entries)+1),
	}
	for index, entry := range m.picker.entries {
		lines := m.pickerEntryLines(entry, index == m.picker.selected)
		layout.lines = append(layout.lines, lines)
		layout.prefixSums = append(layout.prefixSums, layout.prefixSums[len(layout.prefixSums)-1]+len(lines))
	}
	return layout
}

func (m model) pickerEntryLines(entry pickerEntry, selected bool) []string {
	styles := m.styles()
	marker, kind := "  ", "  "
	if selected {
		marker = "› "
	}
	if entry.directory && !entry.selectHere {
		kind = "▸ "
	}
	nameLines := wrapText(m.safePathDisplay(entry.name), max(1, m.width-8))
	lines := make([]string, 0, len(nameLines))
	for index, name := range nameLines {
		if selected {
			name = styles.focus.Render(name)
		}
		if index == 0 {
			lines = append(lines, marker+kind+name)
		} else {
			lines = append(lines, "    "+name)
		}
	}
	if entry.detail != "" {
		for _, detail := range wrapText(m.safePathDisplay(entry.detail), max(1, m.width-8)) {
			lines = append(lines, "    "+styles.muted.Render(detail))
		}
	}
	return lines
}

func (layout pickerLayout) totalHeight() int {
	return layout.prefixSums[len(layout.prefixSums)-1]
}

func (layout pickerLayout) virtualY(entry int) int {
	if entry < 0 || entry >= len(layout.lines) {
		return 0
	}
	return layout.prefixSums[entry]
}

func (layout pickerLayout) entryHeight(entry int) int {
	if entry < 0 || entry >= len(layout.lines) {
		return 1
	}
	return layout.prefixSums[entry+1] - layout.prefixSums[entry]
}

func (layout pickerLayout) entryAtY(y int) (entry, line int, ok bool) {
	if y < 0 || y >= layout.totalHeight() || len(layout.lines) == 0 {
		return 0, 0, false
	}
	upper := sort.Search(len(layout.prefixSums), func(index int) bool {
		return layout.prefixSums[index] > y
	})
	entry = max(0, upper-1)
	return entry, y - layout.prefixSums[entry], true
}

func (m model) pickerHeaderLines() []string {
	styles := m.styles()
	title := "로컬 경로 선택"
	if m.picker.mode == pickerSelectionSet {
		title = "선택 세트 선택"
	} else if m.picker.mode == pickerDockerContext {
		title = "Docker 컨텍스트 선택"
	}
	lines := []string{
		"",
		"  " + styles.title.Render(title) + "  " + styles.muted.Render(m.label(m.picker.field)),
	}
	if m.picker.mode == pickerDockerContext {
		lines = append(lines, "  "+styles.muted.Render("현재 선택한 Docker 엔진이 제공하는 컨텍스트 이름"))
	} else if m.picker.directory == "" {
		lines = append(lines, "  "+styles.muted.Render("현재 폴더 없음"))
	} else {
		for _, pathLine := range wrapPath(m.safePathDisplay(m.picker.directory), max(1, m.width-4)) {
			lines = append(lines, "  "+pathLine)
		}
	}
	return append(lines, "")
}

func (m model) pickerFooterLines(layout pickerLayout, offset, bodyHeight int) []string {
	styles := m.styles()
	lines := []string{""}
	hint := "↑↓ 후보  Enter 열기/선택  ← 상위 폴더  Ctrl+F 전체 내용  Esc 닫기"
	if m.picker.mode == pickerSelectionSet {
		hint = "↑↓ 세트  Enter 선택  ←/Esc 팩 목록  Ctrl+F 전체 내용"
	} else if m.picker.mode == pickerDockerContext {
		hint = "↑↓ 컨텍스트  Enter 선택  Ctrl+F 전체 내용  Esc 닫기"
	}
	for _, hint := range renderWrapped(
		hint,
		max(1, m.width-4),
		styles.muted,
	) {
		lines = append(lines, "  "+hint)
	}
	visibleStart := 0
	if len(m.picker.entries) > 0 {
		visibleStart = m.picker.selected + 1
	}
	if layout.totalHeight() > bodyHeight {
		lines = append(lines, "  "+styles.muted.Render(fmt.Sprintf(
			"선택 %d / %d · 내용 줄 %d–%d / %d",
			visibleStart, len(m.picker.entries), offset+1, min(offset+bodyHeight, layout.totalHeight()), layout.totalHeight(),
		)))
	} else {
		lines = append(lines, "  "+styles.muted.Render(fmt.Sprintf("선택 %d / %d", visibleStart, len(m.picker.entries))))
	}
	return lines
}

func (m model) pickerBodyHeight() int {
	emptyLayout := pickerLayout{prefixSums: []int{0}}
	return max(1, m.height-len(m.pickerHeaderLines())-len(m.pickerFooterLines(emptyLayout, 0, 1)))
}

func (m model) pickerScrollOffset(layout pickerLayout, bodyHeight int) int {
	if len(m.picker.entries) == 0 {
		return 0
	}
	selected := max(0, min(m.picker.selected, len(m.picker.entries)-1))
	start := layout.virtualY(selected)
	height := layout.entryHeight(selected)
	if height >= bodyHeight {
		return min(start, max(0, layout.totalHeight()-bodyHeight))
	}
	return min(max(0, start+height-bodyHeight), max(0, layout.totalHeight()-bodyHeight))
}

func (m model) handlePickerMouseClick(msg tea.MouseClickMsg) (model, tea.Cmd) {
	bodyStart := len(m.pickerHeaderLines())
	bodyHeight := m.pickerBodyHeight()
	visualRow := msg.Y - bodyStart
	if msg.X < 2 || msg.X >= m.width-2 || visualRow < 0 || visualRow >= bodyHeight {
		return m, nil
	}
	layout := m.buildPickerLayout()
	offset := m.pickerScrollOffset(layout, bodyHeight)
	entry, _, ok := layout.entryAtY(offset + visualRow)
	if !ok {
		return m, nil
	}
	selected := max(0, min(m.picker.selected, len(m.picker.entries)-1))
	entryStart := layout.virtualY(entry)
	entryEnd := entryStart + layout.entryHeight(entry)
	if entry != selected && (entryStart < offset || entryEnd > offset+bodyHeight) {
		return m, nil
	}
	m.picker.selected = entry
	return m, nil
}
