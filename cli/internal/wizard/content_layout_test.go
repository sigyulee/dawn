package wizard

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const sampleSuitePath = "/mnt/sample workspace/nested/path/with spaces/fixtures/suite-a"

func Test_View_idle_uses_full_width_and_preserves_ordinary_path_at_120(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 120, 40
	input := m.inputs[m.suiteIDs[0]]
	input.SetValue(sampleSuitePath)
	m.inputs[m.suiteIDs[0]] = input

	// When
	content := ansi.Strip(m.View().Content)

	// Then
	if !strings.Contains(content, sampleSuitePath) {
		t.Fatalf("ordinary path was clipped at 120 columns:\n%s", content)
	}
	if strings.Contains(content, "▏") {
		t.Fatal("idle preparation rail still consumes settings width")
	}
}

func Test_View_preparing_keeps_settings_full_width_and_wraps_progress(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 120, 40
	input := m.inputs[m.suiteIDs[0]]
	input.SetValue(sampleSuitePath)
	m.inputs[m.suiteIDs[0]] = input
	m.preparing = true
	m.logs = []string{"Suites: 저장된 평가 모음과 모든 케이스를 원본 의미 그대로 확인하고 있습니다"}

	// When
	content := ansi.Strip(m.View().Content)

	// Then
	if !strings.Contains(content, sampleSuitePath) {
		t.Fatal("active preparation reduced the form enough to clip an ordinary path")
	}
	if !strings.Contains(normalizeVisible(content), "Suites: 저장된 평가 모음과 모든 케이스를 원본 의미 그대로 확인하고 있습니다") {
		t.Fatalf("preparation prose was not preserved:\n%s", content)
	}
}

func Test_View_wraps_long_error_without_losing_words(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	m.errors["name"] = "선택한 경로를 읽을 수 없습니다 권한을 확인하거나 다른 저장 폴더를 선택한 뒤 다시 시도하세요"

	// When
	content := normalizeVisible(ansi.Strip(m.View().Content))

	// Then
	if !strings.Contains(content, m.errors["name"]) {
		t.Fatalf("error prose was truncated: %q", content)
	}
}

func Test_View_wraps_confirmation_path_from_root_to_leaf(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 120, 40
	missing := "/mnt/sample workspace/scratch/folders/nested/with spaces/temporary/new-cache"
	m.confirmation = &confirmationState{id: 2, intent: pathCheckPrepare, missing: []missingDirectory{{field: "cache", path: missing}}}
	m.focus = slicesIndex(m.fields(), "confirm")
	m.syncFocus()

	// When
	content := ansi.Strip(m.View().Content)

	// Then
	if !strings.Contains(content, missing) {
		t.Fatalf("confirmation hid part of the creation target:\n%s", content)
	}
}

func Test_MouseClick_second_visual_line_targets_wrapped_field(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	input := m.inputs[m.suiteIDs[0]]
	input.SetValue(strings.Repeat("/긴경로", 14))
	m.inputs[m.suiteIDs[0]] = input
	initialSuites := len(m.suiteIDs)

	// When — the first wrapped continuation line occupies the old add-suite Y.
	next, command := m.Update(tea.MouseClickMsg{X: 30, Y: bodyStartRow + 5, Button: tea.MouseLeft})
	m = requireModel(t, next)

	// Then
	if command != nil || m.fields()[m.focus] != m.suiteIDs[0] || m.editing != m.suiteIDs[0] || len(m.suiteIDs) != initialSuites {
		t.Fatal("wrapped continuation line did not retain its logical field hit target")
	}
}

func Test_DetailViewer_restores_field_and_editing_after_escape(t *testing.T) {
	// Given
	m := fixture()
	id := m.suiteIDs[0]
	m.focus = slicesIndex(m.fields(), id)
	m.syncFocus()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	before := m.inputs[id].Value()

	// When
	next, _ = m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'X', Text: "X"})
	m = requireModel(t, next)

	// Then
	if m.fields()[m.focus] != id || !m.inputs[id].Focused() || m.inputs[id].Value() != before+"X" {
		t.Fatal("closing full detail did not restore field focus and editing")
	}
}

func Test_DetailViewer_masks_secret_and_wraps_full_nonsecret_value(t *testing.T) {
	// Given
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, AuthValue: "private-secret-value", Suites: []string{sampleSuitePath}, Concurrency: 1}}})
	m.width, m.height = 80, 24
	m.focus = slicesIndex(m.fields(), "credential")
	m.syncFocus()

	// When
	next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	content := ansi.Strip(m.View().Content)

	// Then
	if strings.Contains(content, "private-secret-value") || !strings.Contains(content, "전체 내용") || !strings.Contains(content, "••••") {
		t.Fatalf("secret detail viewer was unsafe or unavailable:\n%s", content)
	}
}

func Test_View_wide_character_wrapping_stays_inside_terminal(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	input := m.inputs[m.suiteIDs[0]]
	input.SetValue("/samples/한글경로/프로젝트/아주긴폴더이름/또다른폴더/마지막-suite")
	m.inputs[m.suiteIDs[0]] = input

	// When
	content := ansi.Strip(m.View().Content)

	// Then
	if !strings.Contains(content, "/samples/") || !strings.Contains(content, "마지막-suite") {
		t.Fatalf("wide path endpoints were not both visible:\n%s", content)
	}
	for _, line := range strings.Split(content, "\n") {
		if lipgloss.Width(line) > 80 {
			t.Fatalf("wide-character line overflowed: %d %q", lipgloss.Width(line), line)
		}
	}
}

func Test_WrapPath_reconstructs_original_bytes_across_variable_height_lines(t *testing.T) {
	// Given
	path := "/samples/sample volume/한글 프로젝트/매우긴폴더이름/마지막-suite"

	// When
	lines := wrapPath(path, 18)

	// Then
	if got := strings.Join(lines, ""); got != path {
		t.Fatalf("wrapped path changed input bytes: got %q want %q", got, path)
	}
	if len(lines) < 2 {
		t.Fatal("fixture did not exercise variable-height wrapping")
	}
	for _, line := range lines {
		if lipgloss.Width(line) > 18 {
			t.Fatalf("wrapped path line is %d cells: %q", lipgloss.Width(line), line)
		}
	}
}

func Test_Resize_preserves_focused_edit_cursor_after_wrapped_rows_reflow(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	input := m.inputs[m.suiteIDs[0]]
	input.SetValue(strings.Repeat("/한글경로", 18))
	m.inputs[m.suiteIDs[0]] = input
	id := "model"
	m.focus = slicesIndex(m.fields(), id)
	m.syncFocus()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)

	// When
	next, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	m = requireModel(t, next)
	view := m.View()

	// Then
	if m.fields()[m.focus] != id || !m.inputs[id].Focused() || view.Cursor == nil {
		t.Fatal("resize lost logical focus or the real edit cursor")
	}
	if view.Cursor.Position.X >= 160 || view.Cursor.Position.Y >= 50 {
		t.Fatalf("reflowed cursor escaped viewport: %+v", view.Cursor)
	}
}

func Test_DetailViewer_scrolls_wrapped_content_without_changing_field(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 10
	id := m.suiteIDs[0]
	input := m.inputs[id]
	input.SetValue(strings.Repeat("/긴-전체-경로", 30))
	m.inputs[id] = input
	m.focus = slicesIndex(m.fields(), id)
	m.syncFocus()
	m = m.openDetail()
	before := m.detail.scroll

	// When
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = requireModel(t, next)

	// Then
	if m.detail.scroll <= before || m.detail.fieldID != id || m.inputs[id].Value() != input.Value() {
		t.Fatal("detail scroll changed the field or failed to advance")
	}
}

func Test_PreparationPanel_marks_omitted_history_with_detail_action(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	m.preparing = true
	for index := range 12 {
		m.logs = append(m.logs, fmt.Sprintf("단계 %d 완료", index+1))
	}

	// When
	visible := ansi.Strip(strings.Join(m.preparationPanelLines(), "\n"))

	// Then
	if !strings.Contains(visible, "Ctrl+F") {
		t.Fatalf("omitted preparation history had no explicit full-detail route: %q", visible)
	}
}

func Test_View_does_not_show_partial_unfocused_path_at_viewport_edge(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	m.addSuite("/mnt/sample workspace/nested/path/with spaces/fixtures/suite-b")
	for id, value := range map[string]string{
		m.suiteIDs[0]: sampleSuitePath,
		"output":      "/mnt/sample workspace/nested/path/with spaces/fixtures/output",
		"cache":       "/mnt/sample workspace/nested/path/with spaces/fixtures/cache",
	} {
		input := m.inputs[id]
		input.SetValue(value)
		m.inputs[id] = input
	}

	// When
	content := ansi.Strip(m.View().Content)

	// Then
	if strings.Contains(content, "모음 캐시 폴더") && !strings.Contains(content, "\n                      cache") {
		t.Fatalf("viewport exposed only the first half of an unfocused path row:\n%s", content)
	}
}

func Test_MouseClick_blank_partial_row_does_not_focus_hidden_field(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 80, 24
	m.addSuite("/mnt/sample workspace/nested/path/with spaces/fixtures/suite-b")
	for id, value := range map[string]string{
		m.suiteIDs[0]: sampleSuitePath,
		"output":      "/mnt/sample workspace/nested/path/with spaces/fixtures/output",
		"cache":       "/mnt/sample workspace/nested/path/with spaces/fixtures/cache",
	} {
		input := m.inputs[id]
		input.SetValue(value)
		m.inputs[id] = input
	}

	// When
	next, command := m.Update(tea.MouseClickMsg{X: 30, Y: bodyStartRow + m.formHeight() - 1, Button: tea.MouseLeft})
	m = requireModel(t, next)

	// Then
	if command != nil || m.focus != 0 || m.editing != "" {
		t.Fatal("blank viewport-edge row retained a hidden mouse hit target")
	}
}

func normalizeVisible(value string) string {
	return strings.Join(strings.Fields(value), " ")
}
