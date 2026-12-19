package wizard

import (
	"context"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func Test_Model_shows_all_settings_and_actions_in_one_document(t *testing.T) {
	// Given
	m := fixture()

	// When
	fields := m.fields()

	// Then
	for _, id := range []string{"name", "auth", "credential", m.suiteIDs[0], "concurrency", "output", "cache", "scratch", "archive", "volume", "docker", "target", "model", "effort", "samples", "timeout", "retry", "execution", "failfast", "profile", "codex-version", "agent-deadline", "input-stop", "output-stop", "total-stop", "prepare", "start", "cancel"} {
		if !slices.Contains(fields, id) {
			t.Fatalf("single settings document omitted %q", id)
		}
	}
	if slices.Contains(fields, "next") || slices.Contains(fields, "back") {
		t.Fatal("step navigation remains in the single-page setup")
	}
}

func Test_Model_arrows_navigate_only_outside_text_editing(t *testing.T) {
	// Given
	m := fixture()
	nameBefore := m.inputs["name"].Value()

	// When — ordinary typing while only focused must not edit.
	next, _ := m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	m = requireModel(t, next)

	// Then
	if m.inputs["name"].Value() != nameBefore || m.inputs["name"].Focused() {
		t.Fatal("focused text field edited before Enter")
	}

	// When — vertical arrows traverse controls outside edit mode.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = requireModel(t, next)

	// Then
	if m.fields()[m.focus] != "auth" {
		t.Fatalf("down arrow focused %q", m.fields()[m.focus])
	}

	// When — Enter begins editing and left remains a text cursor command.
	m.focus = slices.Index(m.fields(), "name")
	m.syncFocus()
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	m = requireModel(t, next)

	// Then
	if got := m.inputs["name"].Value(); got != "ruzn" {
		t.Fatalf("left arrow did not move the editing cursor: %q", got)
	}

	// When — Escape leaves editing without cancelling.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)

	// Then
	if m.cancelled || m.inputs["name"].Focused() {
		t.Fatal("Escape cancelled instead of leaving edit mode")
	}
}

func Test_Model_tab_leaves_editing_and_moves_focus(t *testing.T) {
	// Given
	m := fixture()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)

	// When
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = requireModel(t, next)

	// Then
	if m.fields()[m.focus] != "auth" || m.inputs["name"].Focused() {
		t.Fatal("Tab did not retain traversal compatibility while editing")
	}
}

func Test_Model_preparation_edit_cancels_and_clears_ready_state(t *testing.T) {
	for _, id := range []string{"credential", "suite0", "concurrency", "cache", "scratch", "archive", "docker"} {
		t.Run(id, func(t *testing.T) {
			// Given
			m := fixture()
			prepContext, cancel := context.WithCancel(context.Background())
			m.prepContext, m.cancelPreparation = prepContext, cancel
			m.ready = true
			m.preparing = true
			m.prepared = Prepared{ID: "prepared-before-edit", CaseCount: 4}
			oldGeneration := m.generation
			m.focus = slices.Index(m.fields(), id)
			m.syncFocus()
			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = requireModel(t, next)

			// When
			next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
			m = requireModel(t, next)

			// Then
			if prepContext.Err() == nil || m.generation != oldGeneration+1 || m.ready || m.preparing || m.prepared.ID != "" {
				t.Fatalf("preparation edit left stale work usable: generation=%d ready=%v preparing=%v prepared=%+v", m.generation, m.ready, m.preparing, m.prepared)
			}
		})
	}
}

func Test_Model_auth_mode_change_invalidates_preparation(t *testing.T) {
	// Given
	m := fixture()
	m.ready = true
	m.prepared = Prepared{ID: "prepared-before-edit"}
	oldGeneration := m.generation
	m.focus = slices.Index(m.fields(), "auth")
	m.syncFocus()

	// When
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = requireModel(t, next)

	// Then
	if m.ready || m.prepared.ID != "" || m.generation != oldGeneration+1 {
		t.Fatal("authentication mode change retained stale preparation")
	}
}

func Test_Model_runtime_edits_retain_ready_state(t *testing.T) {
	for _, id := range []string{"name", "output", "volume", "model", "effort", "samples", "timeout", "retry", "codex-version", "agent-deadline", "input-stop", "output-stop", "total-stop"} {
		t.Run(id, func(t *testing.T) {
			// Given
			m := fixture()
			m.ready = true
			m.prepared = Prepared{ID: "still-ready", CaseCount: 2}
			m.focus = slices.Index(m.fields(), id)
			m.syncFocus()
			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = requireModel(t, next)

			// When
			next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
			m = requireModel(t, next)

			// Then
			if !m.ready || m.prepared.ID != "still-ready" {
				t.Fatalf("runtime-only field %q invalidated preparation", id)
			}
		})
	}
}

func Test_Model_runtime_selectors_retain_ready_state(t *testing.T) {
	for _, id := range []string{"execution", "failfast", "profile"} {
		t.Run(id, func(t *testing.T) {
			// Given
			m := fixture()
			m.ready = true
			m.prepared = Prepared{ID: "still-ready"}
			m.focus = slices.Index(m.fields(), id)
			m.syncFocus()

			// When
			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
			m = requireModel(t, next)

			// Then
			if !m.ready || m.prepared.ID != "still-ready" {
				t.Fatalf("runtime selector %q invalidated preparation", id)
			}
		})
	}
}

func Test_Model_left_and_right_move_between_action_buttons(t *testing.T) {
	// Given
	m := fixture()
	m.focus = slices.Index(m.fields(), "prepare")
	m.syncFocus()

	// When
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = requireModel(t, next)

	// Then
	if m.fields()[m.focus] != "start" {
		t.Fatalf("right arrow focused %q", m.fields()[m.focus])
	}
}
