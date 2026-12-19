package wizard

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func Test_LocalFilesystemInput_preserves_ordinary_home_and_relative_paths_during_preflight(t *testing.T) {
	// Given
	home := t.TempDir()
	t.Setenv("HOME", home)
	homeSuite := filepath.Join(home, "home-suite")
	if err := os.Mkdir(homeSuite, 0o700); err != nil {
		t.Fatal(err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relativeSuite := filepath.Join(t.TempDir(), "relative-suite")
	if err := os.Mkdir(relativeSuite, 0o700); err != nil {
		t.Fatal(err)
	}
	relativeSuite, err = filepath.Rel(workingDirectory, relativeSuite)
	if err != nil {
		t.Fatal(err)
	}

	for _, rawPath := range []string{"~/home-suite", relativeSuite} {
		m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{
			Name: "run", AuthMode: CodexToken, AuthValue: "synthetic-secret", Suites: []string{rawPath}, Concurrency: 1,
		}}})

		// When
		m, check := m.beginPreparation()
		if check == nil {
			t.Fatalf("local path %q did not reach preflight", rawPath)
		}
		checked, ok := check().(pathCheckMsg)

		// Then
		if !ok || len(checked.errors) != 0 {
			t.Fatalf("local path %q did not resolve during preflight: %#v", rawPath, checked.errors)
		}
		if got := m.draft.Suites[0]; got != rawPath {
			t.Fatalf("ordinary local path changed during parse: got=%q want=%q", got, rawPath)
		}
	}
}

func Test_SelectionAndNonPathInputs_keep_existing_outer_whitespace_normalization(t *testing.T) {
	// Given
	m := newModel(context.Background(), Config{Defaults: Draft{
		Basics: Basics{
			Name: "  run name  ", AuthMode: CodexToken, AuthValue: "  synthetic-secret  ",
			Suites: []string{"  selection::fixture.json#sample  "}, Concurrency: 1,
		},
		Model: "  gpt-5.4  ", Effort: "  xhigh  ", Samples: 1, TimeoutSeconds: 1,
	}})

	// When
	if !m.parseBasics() {
		t.Fatal("valid selection fixture did not parse")
	}
	m.draft, m.errors = parseRuntime(m.values(), m.draft)

	// Then
	if m.draft.Name != "run name" || m.draft.AuthValue != "synthetic-secret" {
		t.Fatalf("non-path inputs stopped trimming: name=%q auth=%q", m.draft.Name, m.draft.AuthValue)
	}
	if got := m.draft.Suites[0]; got != "selection::fixture.json#sample" {
		t.Fatalf("selection source stopped trimming: got=%q", got)
	}
	if m.draft.Model != "gpt-5.4" || m.draft.Effort != "xhigh" {
		t.Fatalf("runtime inputs stopped trimming: model=%q effort=%q", m.draft.Model, m.draft.Effort)
	}
}

func Test_InitialLocalFilesystemFields_preserve_trailing_space_through_parse_and_preflight(t *testing.T) {
	// Given
	root := t.TempDir()
	directory := func(name string) string {
		t.Helper()
		path := filepath.Join(root, name+" ")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("trimmed sibling unexpectedly exists for %q: %v", name, err)
		}
		return path
	}
	authPath := filepath.Join(root, "auth.json ")
	if err := os.WriteFile(authPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	draft := Draft{Basics: Basics{
		Name: "run", AuthMode: AuthFile, AuthValue: authPath, Suites: []string{directory("suite")}, Concurrency: 1,
		OutputRoot: directory("output"), CacheRoot: directory("cache"), ScratchRoot: directory("scratch"),
		ImageArchiveDir: directory("archive"), VolumeRoot: directory("volume"),
	}}
	m := newModel(context.Background(), Config{Defaults: draft})

	// When
	if !m.parseBasics() {
		t.Fatalf("literal local fields did not parse: %#v", m.errors)
	}
	m, check := m.beginPathCheck(pathCheckStart)
	if check == nil {
		t.Fatal("literal local fields did not reach path preflight")
	}
	checked, ok := check().(pathCheckMsg)

	// Then
	if !ok || len(checked.errors) != 0 || len(checked.missing) != 0 {
		t.Fatalf("literal local field preflight used a different identity: errors=%#v missing=%#v", checked.errors, checked.missing)
	}
	for field, values := range map[string][2]string{
		"credential": {m.draft.AuthValue, draft.AuthValue},
		"suite":      {m.draft.Suites[0], draft.Suites[0]},
		"output":     {m.draft.OutputRoot, draft.OutputRoot},
		"cache":      {m.draft.CacheRoot, draft.CacheRoot},
		"scratch":    {m.draft.ScratchRoot, draft.ScratchRoot},
		"archive":    {m.draft.ImageArchiveDir, draft.ImageArchiveDir},
		"volume":     {m.draft.VolumeRoot, draft.VolumeRoot},
	} {
		if values[0] != values[1] {
			t.Fatalf("%s path changed: got_bytes=%d want_bytes=%d", field, len(values[0]), len(values[1]))
		}
	}
}

func Test_InitialSuitePath_preserves_isolated_trailing_space_through_complete_lifecycle(t *testing.T) {
	// Given
	root, rawPath := isolatedSpaceDirectory(t, "initial-suite")
	m := newLiteralSuiteModel(rawPath)

	// When / Then
	assertLiteralSuiteLifecycle(t, m, root, rawPath)
}

func Test_PickerSelectedSuitePath_preserves_isolated_trailing_space_through_complete_lifecycle(t *testing.T) {
	// Given
	root, rawPath := isolatedSpaceDirectory(t, "selected-suite")
	m := newLiteralSuiteModel(root)
	field := m.suiteIDs[0]
	m.focus = slices.Index(m.fields(), field)
	m.syncFocus()
	m, load := m.openPicker()
	if load == nil {
		t.Fatal("picker did not open")
	}
	m, _ = m.receivePicker(load().(pickerLoadedMsg))
	selected := slices.IndexFunc(m.picker.entries, func(entry pickerEntry) bool { return entry.path == rawPath })
	if selected < 0 {
		t.Fatal("trailing-space directory was absent from picker")
	}
	m.picker.selected = selected
	m, load = m.updatePicker(tea.KeyPressMsg{Code: tea.KeyEnter})
	if load == nil {
		t.Fatal("picker did not open selected directory")
	}
	m, _ = m.receivePicker(load().(pickerLoadedMsg))
	m, _ = m.updatePicker(tea.KeyPressMsg{Code: tea.KeyEnter})

	// When / Then
	assertLiteralSuiteLifecycle(t, m, root, rawPath)
}

func Test_EditedSuitePath_preserves_deliberate_trailing_space_through_complete_lifecycle(t *testing.T) {
	// Given
	root, rawPath := isolatedSpaceDirectory(t, "edited-suite")
	initialPath := filepath.Join(root, "initial-suite")
	if err := os.Mkdir(initialPath, 0o700); err != nil {
		t.Fatal(err)
	}
	m := newLiteralSuiteModel(initialPath)
	field := m.suiteIDs[0]
	m.focus = slices.Index(m.fields(), field)
	m.syncFocus()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	for _, character := range rawPath {
		next, _ = m.Update(tea.KeyPressMsg{Code: character, Text: string(character)})
		m = requireModel(t, next)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)
	if _, ok := m.canonicalPaths[field]; ok {
		t.Fatal("actual edit resurrected the former canonical sidecar")
	}

	// When / Then
	assertLiteralSuiteLifecycle(t, m, root, rawPath)
}

func newLiteralSuiteModel(path string) model {
	return newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{
		Name: "run", AuthMode: CodexToken, AuthValue: "synthetic-secret", Suites: []string{path}, Concurrency: 1,
	}}})
}

func isolatedSpaceDirectory(t *testing.T, name string) (string, string) {
	t.Helper()
	root := t.TempDir()
	rawPath := filepath.Join(root, name+" ")
	if err := os.Mkdir(rawPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
		t.Fatalf("trimmed sibling unexpectedly exists: %v", err)
	}
	return root, rawPath
}

func assertLiteralSuiteLifecycle(t *testing.T, m model, root, rawPath string) {
	t.Helper()
	field := m.suiteIDs[0]
	if !m.parseBasics() || len(m.draft.Suites) != 1 {
		t.Fatalf("literal suite path did not parse: %#v", m.errors)
	}
	if got := m.draft.Suites[0]; got != rawPath || filepath.Dir(got) != root {
		t.Fatalf("literal suite path changed during parse: got_bytes=%d want_bytes=%d", len(got), len(rawPath))
	}
	result := Result{Draft: m.draft}
	if result.Suites[0] != rawPath {
		t.Fatal("Result changed the literal suite path")
	}
	m, check := m.beginPreparation()
	if check == nil {
		t.Fatal("literal suite path did not reach preflight")
	}
	checked, ok := check().(pathCheckMsg)
	if !ok || len(checked.errors) != 0 {
		t.Fatalf("literal suite path did not resolve during preflight: %#v", checked.errors)
	}
	if _, err := os.Stat(result.Suites[0]); err != nil {
		t.Fatalf("Result no longer identifies the existing literal path: %v", err)
	}
	m.focus = slices.Index(m.fields(), field)
	m.syncFocus()
	m, load := m.openPicker()
	if load == nil {
		t.Fatal("literal suite path did not reopen picker")
	}
	m, _ = m.receivePicker(load().(pickerLoadedMsg))
	if m.picker.directory != rawPath {
		t.Fatalf("picker reopened a different path: got_bytes=%d want_bytes=%d", len(m.picker.directory), len(rawPath))
	}
}
