package wizard

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(20, msg.Width), max(10, msg.Height)
		m.clampDetailScroll()
		m.syncFocus()
		return m, nil
	case tea.BackgroundColorMsg:
		m.darkBackground = msg.IsDark()
		return m, nil
	case progressMsg:
		return m.receiveProgress(msg)
	case preparedMsg:
		return m.receivePrepared(msg)
	case pathCheckMsg:
		return m.receivePathCheck(msg)
	case directoriesCreatedMsg:
		return m.receiveDirectoriesCreated(msg)
	case pickerLoadedMsg:
		return m.receivePicker(msg)
	case selectionPackLoadedMsg:
		return m.receiveSelectionPack(msg)
	case tea.MouseClickMsg:
		return m.handleMouseClick(msg)
	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	default:
		return m, nil
	}
}

func (m model) handleKeyPress(msg tea.KeyPressMsg) (model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m.cancel()
	}
	if m.detail != nil {
		return m.updateDetail(msg)
	}
	if m.picker.open {
		return m.updatePicker(msg)
	}
	if msg.String() == "ctrl+f" {
		return m.openDetail(), nil
	}
	if m.confirmation != nil {
		return m.updateConfirmation(msg)
	}
	if msg.String() == "esc" {
		if m.editing != "" {
			m.editing = ""
			m.syncFocus()
		}
		m.message = ""
		return m, nil
	}
	if msg.String() == "tab" || msg.String() == "shift+tab" {
		delta := 1
		if msg.String() == "shift+tab" {
			delta = -1
		}
		return m.moveFocus(delta), nil
	}
	if m.editing != "" {
		if msg.String() == "enter" {
			m.editing = ""
			m.syncFocus()
			return m, nil
		}
		return m.updateTextInput(msg)
	}

	switch msg.String() {
	case "up":
		return m.moveFocus(-1), nil
	case "down":
		return m.moveFocus(1), nil
	case "enter":
		return m.activate()
	case "ctrl+o":
		return m.openPicker()
	case "ctrl+n":
		m.addSuite("")
		m.invalidatePreparation("모음 목록이 변경되었습니다. 다시 준비하세요.")
		m.focus = slices.Index(m.fields(), m.suiteIDs[len(m.suiteIDs)-1])
		m.editing = m.suiteIDs[len(m.suiteIDs)-1]
		m.syncFocus()
		return m, nil
	case "ctrl+d":
		id := m.fields()[m.focus]
		if strings.HasPrefix(id, "suite") && len(m.suiteIDs) > 1 {
			m.suiteIDs = slices.DeleteFunc(m.suiteIDs, func(value string) bool { return value == id })
			delete(m.inputs, id)
			delete(m.canonicalPaths, id)
			m.invalidatePreparation("모음 목록이 변경되었습니다. 다시 준비하세요.")
			m.syncFocus()
		}
		return m, nil
	case "left":
		return m.moveHorizontal(-1)
	case "right":
		return m.moveHorizontal(1)
	case "space":
		id := m.fields()[m.focus]
		if id == "auth" || id == "execution" || id == "failfast" || id == "target" || id == "profile" {
			return m.activate()
		}
	}
	return m, nil
}

func (m model) updateTextInput(msg tea.KeyPressMsg) (model, tea.Cmd) {
	id := m.editing
	input, ok := m.inputs[id]
	if !ok {
		m.editing = ""
		return m, nil
	}
	before := input.Value()
	input, command := input.Update(msg)
	m.inputs[id] = input
	if input.Value() != before {
		delete(m.canonicalPaths, id)
		if isPreparationField(id) {
			m.invalidatePreparation("준비 설정이 변경되었습니다. 다시 준비하세요.")
		} else {
			m.cancelPendingPathCheck()
		}
	}
	delete(m.errors, id)
	m.message = ""
	return m, command
}

func (m model) handleMouseClick(msg tea.MouseClickMsg) (model, tea.Cmd) {
	if msg.Button != tea.MouseLeft || m.detail != nil {
		return m, nil
	}
	if m.picker.open {
		return m.handlePickerMouseClick(msg)
	}
	if msg.X >= m.formWidth()+2 || m.confirmation != nil {
		return m, nil
	}
	id, ok := m.fieldAtScreenRow(msg.Y)
	if !ok {
		return m, nil
	}
	m.focus = slices.Index(m.fields(), id)
	m.editing = ""
	m.syncFocus()
	return m.activate()
}
