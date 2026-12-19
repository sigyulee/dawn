package wizard

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type detailState struct {
	source         detailSource
	fieldID        string
	restoreFocus   int
	restoreEditing string
	scroll         int
}

type detailSource uint8

const (
	detailForm detailSource = iota + 1
	detailPicker
)

func (m model) openDetail() model {
	fields := m.fields()
	if len(fields) == 0 {
		return m
	}
	m.detail = &detailState{
		source:         detailForm,
		fieldID:        fields[m.focus],
		restoreFocus:   m.focus,
		restoreEditing: m.editing,
	}
	m.editing = ""
	m.syncFocus()
	return m
}

func (m model) openPickerDetail() model {
	m.detail = &detailState{source: detailPicker}
	return m
}

func (m model) closeDetail() model {
	if m.detail == nil {
		return m
	}
	if m.detail.source == detailPicker {
		m.detail = nil
		return m
	}
	restoreFocus, restoreEditing := m.detail.restoreFocus, m.detail.restoreEditing
	m.detail = nil
	m.focus = max(0, min(restoreFocus, len(m.fields())-1))
	if _, ok := m.inputs[restoreEditing]; ok && m.fields()[m.focus] == restoreEditing {
		m.editing = restoreEditing
	}
	m.syncFocus()
	return m
}

func (m model) updateDetail(msg tea.KeyPressMsg) (model, tea.Cmd) {
	detail := *m.detail
	switch msg.String() {
	case "esc", "ctrl+f":
		return m.closeDetail(), nil
	case "up":
		detail.scroll--
	case "down":
		detail.scroll++
	case "pgup":
		detail.scroll -= max(1, m.detailBodyHeight()-1)
	case "pgdown":
		detail.scroll += max(1, m.detailBodyHeight()-1)
	case "home":
		detail.scroll = 0
	case "end":
		detail.scroll = m.detailMaxScroll()
	}
	m.detail = &detail
	m.clampDetailScroll()
	return m, nil
}

func (m *model) clampDetailScroll() {
	if m.detail == nil {
		return
	}
	detail := *m.detail
	detail.scroll = max(0, min(detail.scroll, m.detailMaxScroll()))
	m.detail = &detail
}

func (m model) detailMaxScroll() int {
	return max(0, len(m.detailLines())-m.detailBodyHeight())
}

func (m model) detailBodyHeight() int {
	return max(1, m.height-7)
}

func (m model) detailTitle() string {
	if m.detail == nil {
		return ""
	}
	if m.detail.source == detailPicker {
		switch m.picker.mode {
		case pickerSelectionSet:
			return "선택 세트 선택"
		case pickerDockerContext:
			return "Docker 컨텍스트 선택"
		default:
			return "로컬 경로 선택"
		}
	}
	if label := m.label(m.detail.fieldID); label != "" {
		return label
	}
	switch m.detail.fieldID {
	case "auth":
		return "인증 방식"
	case "execution":
		return "실행 모드"
	case "target":
		return "대상 플랫폼"
	case "profile":
		return "실행 프로필"
	case "failfast":
		return "첫 실패에서 중단"
	case "prepare":
		return "준비하기"
	case "start":
		return "실행 시작"
	case "cancel":
		return "취소"
	case "confirm":
		return "저장 폴더 만들기"
	default:
		return "전체 내용"
	}
}

func (m model) detailLines() []string {
	if m.detail == nil {
		return nil
	}
	if m.detail.source == detailPicker {
		return m.pickerDetailLines()
	}
	id := m.detail.fieldID
	blocks := []string{m.detailValue(id)}
	if fieldError := m.errors[id]; fieldError != "" {
		blocks = append(blocks, "오류\n"+fieldError)
	}
	if id == "confirm" && m.confirmation != nil && m.confirmation.err != "" {
		blocks = append(blocks, "생성 실패\n"+m.confirmation.err)
	}
	if id == "prepare" || id == "start" || id == "confirm" {
		status, _ := m.statusText()
		blocks = append(blocks, "준비 상태\n"+status)
		if len(m.logs) > 0 {
			blocks = append(blocks, "준비 로그\n"+strings.Join(m.logs, "\n"))
		}
	}
	blocks = append(blocks, "설명\n"+m.help())
	return wrapText(strings.Join(blocks, "\n\n"), max(1, m.width-4))
}

func (m model) pickerDetailLines() []string {
	width := max(1, m.width-4)
	locationLabel := "현재 폴더"
	if m.picker.mode == pickerSelectionSet {
		locationLabel = "선택 팩"
	} else if m.picker.mode == pickerDockerContext {
		locationLabel = "Docker 컨텍스트 목록"
	}
	lines := []string{locationLabel}
	if m.picker.mode == pickerDockerContext {
		lines = append(lines, "명시적으로 읽은 컨텍스트 이름")
	} else if m.picker.directory == "" {
		lines = append(lines, "경로 없음")
	} else {
		lines = append(lines, wrapPath(m.safePathDisplay(m.picker.directory), width)...)
	}
	if len(m.picker.entries) > 0 {
		selected := max(0, min(m.picker.selected, len(m.picker.entries)-1))
		entry := m.picker.entries[selected]
		lines = append(lines, "", "선택 항목")
		lines = append(lines, wrapPath(m.safePathDisplay(entry.path), width)...)
		if entry.detail != "" {
			lines = append(lines, wrapText(m.safePathDisplay(entry.detail), width)...)
		}
	}
	if m.picker.err != "" {
		lines = append(lines, "", "오류")
		lines = append(lines, wrapText(m.picker.err, width)...)
	}
	lines = append(lines, "", "설명")
	lines = append(lines, wrapText("Esc 또는 Ctrl+F로 경로 선택의 같은 위치로 돌아갑니다.", width)...)
	return lines
}

func (m model) detailValue(id string) string {
	if input, ok := m.inputs[id]; ok {
		value := visibleInputValue(input)
		if value == "" {
			return "값 없음"
		}
		return value
	}
	switch id {
	case "auth":
		return m.authLabel()
	case "execution":
		return m.draft.ExecutionMode
	case "target":
		return string(m.draft.TargetPlatform)
	case "profile":
		return m.draft.ExecutionProfile
	case "failfast":
		return fmt.Sprintf("%t", m.draft.FailFast)
	case "confirm":
		paths := make([]string, 0, len(m.confirmation.missing))
		for _, missing := range m.confirmation.missing {
			paths = append(paths, m.safePathDisplay(missing.path))
		}
		return strings.Join(paths, "\n")
	default:
		return m.detailTitle()
	}
}

func (m model) detailView(view tea.View) tea.View {
	styles := m.styles()
	content := m.detailLines()
	scroll := max(0, min(m.detail.scroll, max(0, len(content)-m.detailBodyHeight())))
	lines := []string{
		"",
		"  " + styles.title.Render("전체 내용") + "  " + styles.muted.Render(m.detailTitle()),
		"  " + styles.muted.Render("현재 필드의 값과 설명을 원문 그대로 확인합니다."),
		"",
	}
	for row := 0; row < m.detailBodyHeight(); row++ {
		index := scroll + row
		line := ""
		if index < len(content) {
			line = content[index]
		}
		lines = append(lines, "  "+line)
	}
	lines = append(lines,
		"",
		"  "+styles.muted.Render(fmt.Sprintf("내용 줄 %d–%d / %d", min(scroll+1, len(content)), min(scroll+m.detailBodyHeight(), len(content)), len(content))),
		"  "+styles.muted.Render("↑↓/PgUp/PgDn 이동  Home/End  Esc 또는 Ctrl+F 닫기"),
	)
	view.SetContent(strings.Join(lines[:min(len(lines), m.height)], "\n"))
	return view
}
