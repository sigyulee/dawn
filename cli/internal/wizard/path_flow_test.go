package wizard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func Test_PathPicker_completes_an_existing_auth_file_from_ctrl_o(t *testing.T) {
	// Given
	root := t.TempDir()
	authPath := filepath.Join(root, "auth.json")
	if err := os.WriteFile(authPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := fixture()
	input := m.inputs["credential"]
	input.SetValue(filepath.Join(root, "auth"))
	m.inputs["credential"] = input
	m.focus = slices.Index(m.fields(), "credential")
	m.syncFocus()

	// When
	next, load := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	if load == nil {
		t.Fatal("Ctrl+O did not open local path completion")
	}
	next, _ = m.Update(load())
	m = requireModel(t, next)

	// Then
	if !strings.Contains(m.View().Content, "auth.json") {
		t.Fatal("picker did not show the matching local file")
	}

	// When
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)

	// Then
	if m.inputs["credential"].Value() != authPath {
		t.Fatalf("picker selected %q", m.inputs["credential"].Value())
	}
}

func Test_PathPicker_uses_arrows_to_browse_and_escape_to_close(t *testing.T) {
	// Given
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	m := fixture()
	input := m.inputs[m.suiteIDs[0]]
	input.SetValue(child)
	m.inputs[m.suiteIDs[0]] = input
	m.focus = slices.Index(m.fields(), m.suiteIDs[0])
	m.syncFocus()
	next, load := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	next, _ = m.Update(load())
	m = requireModel(t, next)

	// When
	next, load = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = requireModel(t, next)
	next, _ = m.Update(load())
	m = requireModel(t, next)

	// Then
	if m.picker.directory != root || !strings.Contains(m.View().Content, "child") {
		t.Fatalf("left arrow did not open parent: %q", m.picker.directory)
	}

	// When
	next, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)

	// Then
	if command != nil || m.picker.open || m.cancelled || m.inputs[m.suiteIDs[0]].Value() != child {
		t.Fatal("Escape did not close picker without changing the form")
	}
}

func Test_PathPicker_up_and_down_choose_a_candidate(t *testing.T) {
	// Given
	root := t.TempDir()
	first := filepath.Join(root, "a.json")
	second := filepath.Join(root, "b.json")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := fixture()
	input := m.inputs["credential"]
	input.SetValue(root)
	m.inputs["credential"] = input
	m.focus = slices.Index(m.fields(), "credential")
	m.syncFocus()
	next, load := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	next, _ = m.Update(load())
	m = requireModel(t, next)

	// When
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)

	// Then
	if m.inputs["credential"].Value() != second {
		t.Fatalf("down arrow selected %q", m.inputs["credential"].Value())
	}
}

func Test_Prepare_offers_explicit_creation_for_missing_storage(t *testing.T) {
	// Given
	root := t.TempDir()
	suitePath := filepath.Join(root, "suite")
	if err := os.Mkdir(suitePath, 0o700); err != nil {
		t.Fatal(err)
	}
	missingCache := filepath.Join(root, "새-캐시")
	called := false
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, AuthValue: "secret", Suites: []string{suitePath}, Concurrency: 1, CacheRoot: missingCache}}, Prepare: func(_ context.Context, _ Basics, _ func(Progress)) (Prepared, error) {
		called = true
		return Prepared{ID: "prepared"}, nil
	}})

	// When
	m, check := m.beginPreparation()
	if check == nil {
		t.Fatal("prepare skipped local path preflight")
	}
	next, follow := m.Update(check())
	m = requireModel(t, next)

	// Then
	if follow != nil || called {
		t.Fatal("backend ran before storage confirmation")
	}
	if _, err := os.Stat(missingCache); !os.IsNotExist(err) {
		t.Fatalf("storage changed before confirmation: %v", err)
	}
	if !strings.Contains(m.View().Content, filepath.Base(missingCache)) {
		t.Logf("confirmation view:\n%s", m.View().Content)
		t.Fatal("missing storage path is absent from confirmation")
	}

	// When
	next, create := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	if create == nil {
		t.Fatal("confirmation did not return an asynchronous create command")
	}
	next, prepare := m.Update(create())
	m = requireModel(t, next)

	// Then
	if _, err := os.Stat(missingCache); err != nil {
		t.Fatalf("confirmed storage was not created: %v", err)
	}
	if prepare == nil || called {
		t.Fatal("preparation did not resume after confirmed creation")
	}
}

func Test_Prepare_escape_from_creation_confirmation_preserves_form(t *testing.T) {
	// Given
	root := t.TempDir()
	suitePath := filepath.Join(root, "suite")
	if err := os.Mkdir(suitePath, 0o700); err != nil {
		t.Fatal(err)
	}
	missingScratch := filepath.Join(root, "scratch")
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, AuthValue: "secret", Suites: []string{suitePath}, Concurrency: 1, ScratchRoot: missingScratch}}})
	m, check := m.beginPreparation()
	next, _ := m.Update(check())
	m = requireModel(t, next)
	if !strings.Contains(m.View().Content, filepath.Base(missingScratch)) {
		t.Logf("confirmation view:\n%s", m.View().Content)
		t.Fatal("missing storage confirmation was not shown")
	}

	// When
	next, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)

	// Then
	if command != nil || m.cancelled || m.inputs["scratch"].Value() != missingScratch {
		t.Fatal("Escape did not preserve the form while closing confirmation")
	}
	if _, err := os.Stat(missingScratch); !os.IsNotExist(err) {
		t.Fatalf("storage changed after confirmation was closed: %v", err)
	}
}

func Test_Prepare_never_creates_a_missing_auth_file(t *testing.T) {
	// Given
	root := t.TempDir()
	suitePath := filepath.Join(root, "suite")
	if err := os.Mkdir(suitePath, 0o700); err != nil {
		t.Fatal(err)
	}
	missingAuth := filepath.Join(root, "missing-auth.json")
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: AuthFile, AuthValue: missingAuth, Suites: []string{suitePath}, Concurrency: 1}}})

	// When
	m, check := m.beginPreparation()
	next, follow := m.Update(check())
	m = requireModel(t, next)

	// Then
	if follow != nil || m.errors["credential"] == "" {
		t.Fatal("missing auth file did not produce a field error")
	}
	if _, err := os.Stat(missingAuth); !os.IsNotExist(err) {
		t.Fatalf("wizard created a missing auth file: %v", err)
	}
}

func Test_Prepare_never_creates_a_missing_local_suite(t *testing.T) {
	// Given
	missingSuite := filepath.Join(t.TempDir(), "missing-suite")
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, AuthValue: "secret", Suites: []string{missingSuite}, Concurrency: 1}}})

	// When
	m, check := m.beginPreparation()
	next, follow := m.Update(check())
	m = requireModel(t, next)

	// Then
	if follow != nil || m.errors[m.suiteIDs[0]] == "" {
		t.Fatal("missing suite did not produce a recoverable field error")
	}
	if _, err := os.Stat(missingSuite); !os.IsNotExist(err) {
		t.Fatalf("wizard created an empty suite directory: %v", err)
	}
}

func Test_StorageConfirmation_creation_failure_offers_retry_and_path_edit(t *testing.T) {
	// Given
	m := fixture()
	missing := filepath.Join(t.TempDir(), "blocked-cache")
	input := m.inputs["cache"]
	input.SetValue(missing)
	m.inputs["cache"] = input
	m.confirmation = &confirmationState{id: 11, intent: pathCheckPrepare, missing: []missingDirectory{{field: "cache", path: missing}}}
	m.focus = slices.Index(m.fields(), "confirm")
	m.syncFocus()

	// When
	m, command := m.receiveDirectoriesCreated(directoriesCreatedMsg{id: 11, intent: pathCheckPrepare, err: errors.New("permission denied")})

	// Then
	if command != nil || !strings.Contains(m.View().Content, "다시 시도") || !strings.Contains(m.View().Content, "경로 수정") {
		t.Fatal("creation failure did not expose both recovery actions")
	}

	// When
	next, retry := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)

	// Then
	if retry == nil {
		t.Fatal("retry action did not return an asynchronous create command")
	}

	// When
	m.confirmation.creating = false
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)

	// Then
	if m.confirmation != nil || m.fields()[m.focus] != "cache" || m.inputs["cache"].Value() != missing {
		t.Fatal("path-edit recovery did not preserve and focus the original value")
	}
}
