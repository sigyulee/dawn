package wizard

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

func (m model) updateConfirmation(msg tea.KeyPressMsg) (model, tea.Cmd) {
	confirmation := m.confirmation
	switch msg.String() {
	case "left", "right":
		confirmation.selected = 1 - confirmation.selected
		return m, nil
	case "esc":
		m.closeConfirmation()
		return m, nil
	case "enter":
		if confirmation.selected == 1 {
			m.closeConfirmation()
			return m, nil
		}
		confirmation.creating = true
		confirmation.err = ""
		paths := append([]missingDirectory(nil), confirmation.missing...)
		id, intent := confirmation.id, confirmation.intent
		return m, createDirectoriesCmd(m.ctx, id, intent, paths)
	default:
		return m, nil
	}
}

func (m *model) closeConfirmation() {
	field := m.confirmation.missing[0].field
	m.confirmation = nil
	m.focus = slicesIndex(m.fields(), field)
	m.message = "경로를 수정하거나 다시 시도할 수 있습니다."
	m.syncFocus()
}

func createDirectoriesCmd(ctx context.Context, id int, intent pathCheckIntent, paths []missingDirectory) tea.Cmd {
	return func() tea.Msg {
		if err := beforeDirectoryCreation(ctx); err != nil {
			return directoriesCreatedMsg{id: id, intent: intent, err: err}
		}
		for _, missing := range paths {
			if err := ctx.Err(); err != nil {
				return directoriesCreatedMsg{id: id, intent: intent, err: err}
			}
			if err := os.MkdirAll(missing.path, 0o700); err != nil {
				return directoriesCreatedMsg{id: id, intent: intent, err: fmt.Errorf("%s: %w", missing.path, err)}
			}
		}
		return directoriesCreatedMsg{id: id, intent: intent}
	}
}

func (m model) receiveDirectoriesCreated(msg directoriesCreatedMsg) (model, tea.Cmd) {
	if m.confirmation == nil || msg.id != m.confirmation.id || msg.intent != m.confirmation.intent {
		return m, nil
	}
	m.confirmation.creating = false
	if msg.err != nil {
		m.confirmation.err = safeText(msg.err.Error(), m.draft.AuthValue)
		m.message = "폴더를 만들지 못했습니다. 경로를 수정하거나 다시 시도하세요."
		return m, nil
	}
	if m.detail != nil && m.detail.source == detailForm && m.detail.fieldID == "confirm" {
		m = m.closeDetail()
	}
	m.confirmation = nil
	m.message = "선택한 저장 폴더를 만들었습니다."
	m.syncFocus()
	return m.resumePathCheckedAction(msg.intent)
}
