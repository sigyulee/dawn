package wizard

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestLayoutFitsEveryControlAtSupportedSizes(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {160, 50}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			// Given
			m := fixture()
			m.width, m.height = size[0], size[1]
			for id, input := range m.inputs {
				input.SetValue(strings.Repeat("한글/", 30))
				m.inputs[id] = input
			}
			for index, id := range m.fields() {
				m.focus = index
				m.syncFocus()
				if _, ok := m.inputs[id]; ok {
					next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
					m = requireModel(t, next)
				}

				// When
				view := m.View()

				// Then
				if lipgloss.Height(view.Content) > size[1] {
					t.Fatalf("height overflow at control %d (%s): rendered=%d logical=%d", index, id, lipgloss.Height(view.Content), len(strings.Split(view.Content, "\n")))
				}
				for _, line := range strings.Split(view.Content, "\n") {
					if lipgloss.Width(line) > size[0] {
						t.Fatalf("width overflow at control %d", index)
					}
				}
				if view.Cursor != nil && (view.Cursor.Position.X >= size[0] || view.Cursor.Position.Y >= size[1]) {
					t.Fatalf("cursor overflow at control %d: %+v", index, view.Cursor)
				}
			}
		})
	}
}

func TestCJKCursorAnchorsAfterWideCharacters(t *testing.T) {
	// Given
	m := fixture()
	input := m.inputs["name"]
	input.SetValue("한글中文")
	input.CursorEnd()
	m.inputs["name"] = input
	m.syncFocus()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	// When
	view := m.View()
	// Then
	if view.Cursor == nil || view.Cursor.Position.X != 30 || view.Cursor.Position.Y < 4 {
		t.Fatalf("incorrect IME cursor: %+v", view.Cursor)
	}
}

func TestCredentialRemainsMaskedWhileFocused(t *testing.T) {
	// Given
	m := fixture()
	m.draft.AuthMode = OpenAIKey
	input := m.inputs["credential"]
	input.SetValue("sk-secret")
	m.inputs["credential"] = input
	m.focus = 2
	m.syncFocus()
	// When
	view := m.View()
	// Then
	if strings.Contains(view.Content, "sk-secret") || !strings.Contains(view.Content, "•••") {
		t.Fatal("credential mask is missing")
	}
}

func Test_View_uses_plain_korean_labels_and_preserves_literal_model_handle(t *testing.T) {
	// Given
	m := fixture()
	m.width, m.height = 120, 40

	// When
	content := m.View().Content

	// Then
	for _, visible := range []string{"기본 설정", "저장 위치와 Docker", "실행 설정", "준비와 실행", "gpt-5.4"} {
		if !strings.Contains(content, visible) {
			t.Fatalf("visible contract omitted %q", visible)
		}
	}
}

func Test_RenderInput_marks_left_truncation_when_value_is_wider_than_field(t *testing.T) {
	// Given
	input := textinput.New()
	input.SetVirtualCursor(false)
	input.SetWidth(12)
	input.SetValue("/samples/long/path/suite-a")
	input.CursorEnd()

	// When
	visible, _ := renderInput(input, stylesForBackground(true).muted)
	visible = ansi.Strip(visible)

	// Then
	if !strings.HasPrefix(visible, "…") || lipgloss.Width(visible) > 12 {
		t.Fatalf("left-truncated path lacks a bounded marker: %q", visible)
	}
}
