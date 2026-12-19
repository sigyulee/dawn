package wizard

import (
	"fmt"

	"charm.land/lipgloss/v2"
)

const maxPreparationPanelLines = 6

func (m model) footerHeight() int {
	return 1 + len(m.preparationPanelLines()) + len(m.helpLines()) + 1 + len(m.keyHintLines())
}

func (m model) footerLines(layout formLayout, offset int) []string {
	styles := m.styles()
	lines := []string{""}
	for _, line := range m.preparationPanelLines() {
		lines = append(lines, "  "+line)
	}
	for _, line := range m.helpLines() {
		lines = append(lines, "  "+line)
	}
	if layout.totalHeight() > m.formHeight() {
		lines = append(lines, "  "+styles.muted.Render(fmt.Sprintf(
			"내용 줄 %d–%d / %d",
			offset+1,
			min(offset+m.formHeight(), layout.totalHeight()),
			layout.totalHeight(),
		)))
	} else {
		lines = append(lines, "")
	}
	for _, line := range m.keyHintLines() {
		lines = append(lines, "  "+line)
	}
	return lines
}

func (m model) preparationPanelLines() []string {
	text, style := m.statusText()
	statusLines := renderWrapped(text, m.formWidth(), style)
	if !m.preparationActive() {
		return statusLines
	}
	styles := m.styles()
	lines := append([]string{styles.focus.Render("준비 상태")}, statusLines...)
	budget := max(0, maxPreparationPanelLines-len(lines))
	if budget == 0 || len(m.logs) == 0 {
		return lines
	}
	selected := make([][]string, 0, len(m.logs))
	used := 0
	for index := len(m.logs) - 1; index >= 0; index-- {
		wrapped := renderWrapped(m.logs[index], m.formWidth(), styles.muted)
		if used+len(wrapped) > budget {
			break
		}
		selected = append(selected, wrapped)
		used += len(wrapped)
	}
	omitted := len(selected) < len(m.logs)
	if omitted && budget > 0 {
		for used >= budget && len(selected) > 0 {
			oldest := selected[len(selected)-1]
			selected = selected[:len(selected)-1]
			used -= len(oldest)
		}
	}
	for index := len(selected) - 1; index >= 0; index-- {
		lines = append(lines, selected[index]...)
	}
	if omitted && len(lines) < maxPreparationPanelLines {
		lines = append(lines, styles.muted.Render("Ctrl+F에서 준비 로그 전체 보기"))
	}
	return lines
}

func (m model) preparationActive() bool {
	return m.checkingPaths || m.preparing || m.prepError != "" || m.ready
}

func (m model) statusText() (string, lipgloss.Style) {
	styles := m.styles()
	switch {
	case m.checkingPaths:
		return "… 로컬 경로 확인 중", styles.focus
	case m.preparing:
		return "… 환경 준비 중", styles.focus
	case m.prepError != "":
		return "! 준비 실패 · " + m.prepError, styles.error
	case m.ready:
		status := fmt.Sprintf("✓ 준비 완료 · 케이스 %d개 · 모음 %d개", m.prepared.CaseCount, len(m.prepared.SuitePaths))
		if policy := m.prepared.Platform; policy != nil && (policy.Requested != "" || policy.DaemonNative != "" || policy.Effective != "" || policy.Mode != "") {
			status += fmt.Sprintf(" · 플랫폼 요청 %s · 데몬 %s · 유효 %s · %s", unknownIfEmpty(string(policy.Requested)), unknownIfEmpty(string(policy.DaemonNative)), unknownIfEmpty(string(policy.Effective)), unknownIfEmpty(string(policy.Mode)))
		}
		return status, styles.ready
	default:
		return "준비 전 · 설정을 검토한 뒤 [ 준비하기 ]를 선택하세요.", styles.muted
	}
}

func unknownIfEmpty(value string) string {
	if value == "" {
		return "알 수 없음"
	}
	return value
}

func (m model) helpLines() []string {
	styles := m.styles()
	text, style := m.help(), lipgloss.NewStyle()
	if fieldError := m.errors[m.fields()[m.focus]]; fieldError != "" {
		text, style = fieldError, styles.error
	} else if m.message != "" {
		text, style = m.message, styles.error
	}
	return renderWrapped(text, m.formWidth(), style)
}

func (m model) keyHintLines() []string {
	return renderWrapped(
		"↑↓ 이동  ←→ 선택  Enter 편집/실행  Ctrl+O 선택  Ctrl+F 전체 내용  Esc 닫기  Ctrl+C 취소",
		m.formWidth(),
		m.styles().muted,
	)
}
