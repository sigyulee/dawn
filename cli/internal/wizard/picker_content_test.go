package wizard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func Test_PickerFilesystemDisplay_escapes_controls_without_changing_raw_path(t *testing.T) {
	// Given — the fixture contains escaped source literals, never an active OSC in output.
	root := t.TempDir()
	control := string([]byte{0x1b}) + "]52;c;clipboard-payload" + string([]byte{0x07})
	childName := "entry-" + control + "-name-tail"
	childPath := filepath.Join(root, childName)
	if err := os.Mkdir(childPath, 0o700); err != nil {
		t.Fatal(err)
	}
	m := fixture()
	m.width, m.height = 120, 40
	m.picker = pickerState{open: true, loading: true, request: 1, field: m.suiteIDs[0], mode: pickerDirectory}
	loaded, ok := loadPickerCmd(1, m.suiteIDs[0], pickerDirectory, root, false)().(pickerLoadedMsg)
	if !ok {
		t.Fatal("picker command returned an unexpected message")
	}
	m, _ = m.receivePicker(loaded)
	childIndex := -1
	for index, entry := range m.picker.entries {
		if entry.name == childName {
			childIndex = index
			if entry.path != childPath {
				t.Fatal("picker changed the raw filesystem identity")
			}
		}
	}
	if childIndex < 0 {
		t.Fatal("real filesystem child was not loaded")
	}

	// When — render the list, open the raw directory, then render picker-local detail.
	list := m.View().Content
	m.picker.selected = childIndex
	next, open := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	if open == nil {
		t.Fatal("selected raw directory did not return an open command")
	}
	next, _ = m.Update(open())
	m = requireModel(t, next)
	if m.picker.directory != childPath {
		t.Fatal("opening the displayed entry changed its raw path")
	}
	header := m.View().Content
	next, _ = m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	detail := m.View().Content

	// Then — all display surfaces expose a visible escaped identity and no active control bytes.
	leaks := make([]string, 0, 3)
	incomplete := make([]string, 0, 3)
	for _, surface := range []struct{ name, content string }{{"list", list}, {"header", header}, {"detail", detail}} {
		name, content := surface.name, surface.content
		if strings.Contains(content, control) || strings.Contains(content, "\x1b]52;") || strings.ContainsRune(content, '\x07') {
			leaks = append(leaks, name)
		}
		if !strings.Contains(content, "␛") || !strings.Contains(content, "␇") || !strings.Contains(content, "name-tail") {
			incomplete = append(incomplete, fmt.Sprintf(
				"%s(escape=%t,terminator=%t,tail=%t)",
				name,
				strings.Contains(content, "␛"),
				strings.Contains(content, "␇"),
				strings.Contains(content, "name-tail"),
			))
		}
	}
	if len(leaks) > 0 {
		t.Fatalf("terminal control reached picker surfaces: %v", leaks)
	}
	if len(incomplete) > 0 {
		t.Fatalf("picker surfaces did not expose an unambiguous safe identity: %v", incomplete)
	}
}

func Test_PickerView_wraps_directory_and_entry_identity_without_ellipsis(t *testing.T) {
	for _, width := range []int{80, 120} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			// Given
			directory := "/samples/" + strings.Repeat("complete-directory-segment/", 7) + "directory-tail"
			entryName := strings.Repeat("긴-항목-이름-", 16) + "entry-tail"
			m := fixture()
			m.width, m.height = width, 40
			m.picker = pickerState{
				open:      true,
				field:     m.suiteIDs[0],
				mode:      pickerDirectory,
				directory: directory,
				entries:   []pickerEntry{{name: entryName, path: directory + "/" + entryName, directory: true}},
			}

			// When
			content := ansi.Strip(m.View().Content)

			// Then
			for _, endpoint := range []string{"/samples/", "directory-tail", "긴-항목-이름-", "entry-tail"} {
				if !strings.Contains(content, endpoint) {
					t.Fatalf("picker at %d columns hid %q:\n%s", width, endpoint, content)
				}
			}
			if strings.Contains(content, "…") {
				t.Fatalf("picker at %d columns still uses primary ellipsis:\n%s", width, content)
			}
		})
	}
}

func Test_PickerDetail_restores_directory_and_selection_after_escape(t *testing.T) {
	// Given
	selectedPath := "/samples/" + strings.Repeat("nested-segment/", 10) + "selected-entry"
	m := fixture()
	m.width, m.height = 80, 24
	m.picker = pickerState{
		open:      true,
		field:     m.suiteIDs[0],
		mode:      pickerDirectory,
		directory: "/samples/complete-picker-directory",
		entries: []pickerEntry{
			{name: "first", path: "/samples/complete-picker-directory/first", directory: true},
			{name: "selected-entry", path: selectedPath, directory: true},
		},
		selected: 1,
	}

	// When
	next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	detail := ansi.Strip(m.View().Content)

	// Then
	if !strings.Contains(detail, "전체 내용") || !strings.Contains(detail, "selected-entry") {
		t.Fatalf("picker full detail did not expose selected identity:\n%s", detail)
	}

	// When
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)

	// Then
	if !m.picker.open || m.picker.selected != 1 || m.picker.directory != "/samples/complete-picker-directory" {
		t.Fatal("closing picker detail did not restore picker geometry and selection")
	}
}

func Test_PickerError_tail_beyond_500_cells_is_available_in_detail(t *testing.T) {
	// Given
	tail := "PICKER-ERROR-TAIL"
	m := fixture()
	m.width, m.height = 80, 24
	m.picker = pickerState{open: true, request: 7, field: m.suiteIDs[0], mode: pickerDirectory}
	longError := strings.Repeat("읽기 오류 상세 ", 80) + tail

	// When
	m, _ = m.receivePicker(pickerLoadedMsg{request: 7, field: m.suiteIDs[0], err: errors.New(longError)})
	next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = requireModel(t, next)
	detail := ansi.Strip(m.View().Content)

	// Then
	if !strings.Contains(detail, tail) {
		t.Fatalf("picker detail lost sanitized error tail:\n%s", detail)
	}
}

func Test_PickerMouseClick_maps_wrapped_visual_line_to_entry(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	m.picker = pickerState{
		open:      true,
		field:     m.suiteIDs[0],
		mode:      pickerDirectory,
		directory: "/samples/picker",
		entries: []pickerEntry{
			{name: strings.Repeat("긴-항목-", 20), path: "/samples/picker/first", directory: true},
			{name: "second", path: "/samples/picker/second", directory: true},
		},
		selected: 1,
	}
	headerHeight := len(m.pickerHeaderLines())

	// When — click the first entry's second wrapped visual line.
	next, command := m.Update(tea.MouseClickMsg{X: 12, Y: headerHeight + 1, Button: tea.MouseLeft})
	m = requireModel(t, next)

	// Then
	if command != nil || !m.picker.open || m.picker.selected != 0 {
		t.Fatal("picker mouse hit-testing ignored variable entry height")
	}
}
