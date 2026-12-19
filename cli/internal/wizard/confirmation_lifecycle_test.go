package wizard

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func Test_StorageConfirmation_success_closes_open_detail_before_source_removal(t *testing.T) {
	// Given — an approved asynchronous create is in flight.
	missing := filepath.Join(t.TempDir(), "created-cache")
	m := fixture()
	m.confirmation = &confirmationState{
		id:      17,
		intent:  pathCheckPrepare,
		missing: []missingDirectory{{field: "cache", path: missing}},
	}
	m.focus = slicesIndex(m.fields(), "confirm")
	m.syncFocus()
	next, create := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	if create == nil || !m.confirmation.creating {
		t.Fatal("confirmation did not start asynchronous creation")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	if m.detail == nil || m.detail.fieldID != "confirm" {
		t.Fatal("confirmation detail did not open while creation was pending")
	}

	// When — creation succeeds before the user closes detail.
	next, continuation := m.Update(create())
	m = requireModel(t, next)
	if m.cancelPreparation != nil {
		defer m.cancelPreparation()
	}
	var renderPanic any
	var content string
	func() {
		defer func() { renderPanic = recover() }()
		content = ansi.Strip(m.View().Content)
	}()

	// Then — the detail is resolved before its source disappears and preparation resumes.
	if renderPanic != nil {
		t.Fatal("creation completion left a dangling confirmation detail")
	}
	if m.confirmation != nil || m.detail != nil || continuation == nil || !m.preparing {
		t.Fatal("successful creation did not atomically close detail and resume preparation")
	}
	if m.fields()[m.focus] != "prepare" || !strings.Contains(content, "평가 실행 설정") {
		t.Fatal("successful creation did not restore a coherent main-form focus")
	}
	if _, err := os.Stat(missing); err != nil {
		t.Fatalf("approved storage directory was not created: %v", err)
	}
}

func Test_StorageConfirmation_failure_keeps_open_detail_and_recovery_focus(t *testing.T) {
	// Given
	m := fixture()
	m.confirmation = &confirmationState{
		id:       23,
		intent:   pathCheckPrepare,
		missing:  []missingDirectory{{field: "cache", path: "/blocked-cache"}},
		creating: true,
	}
	m.focus = slicesIndex(m.fields(), "confirm")
	m.syncFocus()
	m = m.openDetail()

	// When
	m, command := m.receiveDirectoriesCreated(directoriesCreatedMsg{
		id:     23,
		intent: pathCheckPrepare,
		err:    errors.New("permission denied; choose a different path"),
	})
	content := ansi.Strip(m.View().Content)

	// Then
	if command != nil || m.confirmation == nil || m.detail == nil || m.confirmation.creating {
		t.Fatal("failed creation discarded its live recovery detail")
	}
	if m.fields()[m.focus] != "confirm" || !strings.Contains(content, "choose a different path") {
		t.Fatal("failed creation did not preserve confirmation focus and complete error detail")
	}
}
