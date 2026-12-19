package wizard

import "strings"

type canonicalPathValue struct {
	raw     string
	display string
}

func (m model) effectiveInputValue(id string) (string, bool) {
	input, ok := m.inputs[id]
	if !ok {
		return "", false
	}
	display := input.Value()
	canonical, ok := m.canonicalPaths[id]
	if ok && display == canonical.display {
		return canonical.raw, true
	}
	if m.isLiteralFilesystemInput(id, display) {
		return display, true
	}
	return display, false
}

func (m model) isLiteralFilesystemInput(id, value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}
	mode, ok := m.pickerMode(id)
	if !ok || !isFilesystemPickerMode(mode) {
		return false
	}
	return !strings.HasPrefix(id, "suite") || !isSelectionPath(value)
}

func isFilesystemPickerMode(mode pickerMode) bool {
	return mode == pickerFile || mode == pickerDirectory || mode == pickerSuite
}

func (m model) inputValue(id string) string {
	value, _ := m.effectiveInputValue(id)
	return value
}

func (m model) parsedInputValue(id string) string {
	value, exact := m.effectiveInputValue(id)
	if strings.HasPrefix(id, "suite") && isSelectionPath(value) {
		return strings.TrimSpace(value)
	}
	if exact {
		return value
	}
	return strings.TrimSpace(value)
}

func (m model) safePathDisplay(value string) string {
	secret := m.draft.AuthValue
	if m.draft.AuthMode == AuthFile {
		secret = ""
	}
	return safeFilesystemDisplay(value, secret)
}

func (m *model) setCanonicalPath(id, raw string) {
	input := m.inputs[id]
	input.SetValue(m.safePathDisplay(raw))
	m.inputs[id] = input
	m.canonicalPaths[id] = canonicalPathValue{raw: raw, display: input.Value()}
}
