package wizard

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func Test_PickerChosenPath_preserves_raw_bytes_through_form_parse_preflight_and_result(t *testing.T) {
	// Given
	m, field, rawPath, activeSequence := chooseHostileDirectory(t)

	// Then — the display is inert, while consumers receive the exact existing path.
	if got := m.values()[field]; got != rawPath {
		t.Fatalf("chosen raw path changed before parsing: got_bytes=%d want_bytes=%d", len(got), len(rawPath))
	}
	if _, err := os.Stat(m.values()[field]); err != nil {
		t.Fatalf("chosen canonical path no longer resolves: %v", err)
	}
	assertSafeChosenPathDisplay(t, m, field, activeSequence)
	if !m.parseBasics() || len(m.draft.Suites) == 0 || m.draft.Suites[0] != rawPath {
		t.Fatal("parse did not preserve the chosen canonical suite path")
	}
	result := Result{Draft: m.draft}
	if result.Suites[0] != rawPath {
		t.Fatal("result did not retain the chosen canonical suite path")
	}
	m, check := m.beginPreparation()
	if check == nil {
		t.Fatal("chosen canonical path did not reach preparation preflight")
	}
	checked, ok := check().(pathCheckMsg)
	if !ok || len(checked.errors) != 0 {
		t.Fatal("preflight did not resolve the chosen canonical path")
	}
}

func Test_PickerChosenPath_survives_nonmutating_edit_and_reopens_raw_until_replaced(t *testing.T) {
	// Given
	m, field, rawPath, _ := chooseHostileDirectory(t)
	display := m.inputs[field].Value()

	// When — edit focus, caret motion, resize, and Escape make no text mutation.
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	for _, message := range []tea.Msg{
		tea.KeyPressMsg{Code: tea.KeyLeft},
		tea.KeyPressMsg{Code: tea.KeyRight},
		tea.WindowSizeMsg{Width: 160, Height: 50},
		tea.KeyPressMsg{Code: tea.KeyEscape},
	} {
		next, _ = m.Update(message)
		m = requireModel(t, next)
	}
	if m.inputs[field].Value() != display || m.values()[field] != rawPath {
		t.Fatal("nonmutating edit lifecycle discarded the chosen canonical path")
	}

	// When — reopen through Ctrl+O.
	next, load := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	if load == nil {
		t.Fatal("canonical path did not reopen the picker")
	}
	next, _ = m.Update(load())
	m = requireModel(t, next)
	if m.picker.directory != rawPath {
		t.Fatal("picker reopen used the sanitized display instead of the raw directory")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)

	// When — the user actually clears and replaces the text.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	if m.values()[field] == rawPath {
		t.Fatal("first actual text mutation did not clear the canonical override")
	}
	replacement := filepath.Dir(rawPath)
	input := m.inputs[field]
	input.SetValue(replacement)
	m.inputs[field] = input
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)

	// Then — replacement is literal; graphic symbols are never decoded back to raw bytes.
	if got := m.values()[field]; got != replacement || got == rawPath {
		t.Fatal("actual user replacement did not permanently clear the canonical override")
	}
	input = m.inputs[field]
	input.SetValue(display)
	m.inputs[field] = input
	if m.values()[field] == rawPath {
		t.Fatal("visible control symbols were ambiguously decoded after replacement")
	}
}

func Test_InitialDraftPath_preserves_control_and_boundary_whitespace_as_canonical(t *testing.T) {
	// Given
	root, rawPath, activeSequence := hostileDirectory(t)
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{
		Name: "run", AuthMode: CodexToken, AuthValue: "synthetic-secret", Suites: []string{rawPath}, Concurrency: 1,
	}}})
	field := m.suiteIDs[0]

	// Then
	if got := m.values()[field]; got != rawPath || filepath.Dir(got) != root {
		t.Fatalf("initial raw path changed: got_bytes=%d want_bytes=%d", len(got), len(rawPath))
	}
	assertSafeChosenPathDisplay(t, m, field, activeSequence)
	if !m.parseBasics() || m.draft.Suites[0] != rawPath {
		t.Fatal("initial canonical path was normalized during parsing")
	}
}

func chooseHostileDirectory(t *testing.T) (model, string, string, string) {
	t.Helper()
	root, rawPath, activeSequence := hostileDirectory(t)
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{
		Name: "run", AuthMode: CodexToken, AuthValue: "synthetic-secret", Suites: []string{root}, Concurrency: 1,
	}}})
	field := m.suiteIDs[0]
	m.focus = slicesIndex(m.fields(), field)
	m.syncFocus()
	m, load := m.openPicker()
	if load == nil {
		t.Fatal("picker did not open")
	}
	m, _ = m.receivePicker(load().(pickerLoadedMsg))
	for index, entry := range m.picker.entries {
		if entry.path == rawPath {
			m.picker.selected = index
			break
		}
	}
	m, load = m.updatePicker(tea.KeyPressMsg{Code: tea.KeyEnter})
	if load == nil {
		t.Fatal("raw child was not opened")
	}
	m, _ = m.receivePicker(load().(pickerLoadedMsg))
	m, _ = m.updatePicker(tea.KeyPressMsg{Code: tea.KeyEnter})
	return m, field, rawPath, activeSequence
}

func hostileDirectory(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	activeSequence := string([]byte{0x1b}) + "]52;c;canonical-path" + string([]byte{0x07})
	name := " boundary-" + activeSequence + "-tab\tline\n-tail "
	rawPath := filepath.Join(root, name)
	if err := os.Mkdir(rawPath, 0o700); err != nil {
		t.Fatal(err)
	}
	return root, rawPath, activeSequence
}

func assertSafeChosenPathDisplay(t *testing.T, m model, field, activeSequence string) {
	t.Helper()
	m.focus = slicesIndex(m.fields(), field)
	m.syncFocus()
	main := ansi.Strip(m.View().Content)
	m = m.openDetail()
	detail := ansi.Strip(m.View().Content)
	for name, content := range map[string]string{"main": main, "detail": detail} {
		if strings.Contains(content, activeSequence) || strings.ContainsRune(content, '\x07') {
			t.Fatalf("active filesystem control reached %s display", name)
		}
		for _, marker := range []string{"␛", "␇", "␉", "␊", "-tail"} {
			if !strings.Contains(content, marker) {
				t.Fatalf("%s display omitted a visible canonical marker", name)
			}
		}
	}
}
