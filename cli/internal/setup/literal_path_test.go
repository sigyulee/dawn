package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func TestPickedLiteralPathsSurviveNormalizePreflightPrepareAndBuild(t *testing.T) {
	// Given
	session, draft := testSession(t)
	root := t.TempDir()
	literalPath := func(name string) string { return filepath.Join(root, name+" \t\n") }
	suitePath := literalPath("suite")
	if err := os.Rename(draft.Suites[0], suitePath); err != nil {
		t.Fatal(err)
	}
	draft.Suites = []string{suitePath}
	draft.OutputRoot = literalPath("output")
	draft.CacheRoot = literalPath("cache")
	draft.ScratchRoot = literalPath("scratch")
	draft.ImageArchiveDir = literalPath("archive")
	draft.VolumeRoot = literalPath("volume")
	var imageConfig localexecutor.ImagePrepareConfig
	session.config.PrepareImages = func(_ context.Context, cfg localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		imageConfig = cfg
		return cases, nil
	}
	inspection, err := session.InspectStorage(draft.Basics)
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.Missing) != 5 {
		t.Fatalf("literal missing storage paths were not inspected: %#v", inspection)
	}

	// When
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft.OutputRoot = literalPath("runtime-output")
	draft.VolumeRoot = literalPath("runtime-volume")
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.SuitePaths) != 1 || prepared.SuitePaths[0] != suitePath {
		t.Fatalf("literal suite path changed: %#v", prepared.SuitePaths)
	}
	if imageConfig.ScratchRoot != literalPath("scratch") || imageConfig.ArchiveDir != literalPath("archive") {
		t.Fatalf("literal image paths changed: %#v", imageConfig)
	}
	if run.OutputRoot != literalPath("runtime-output") || run.Executor.VolumeRoot != literalPath("runtime-volume") {
		t.Fatalf("literal runtime paths changed: %#v", run)
	}
	for _, path := range []string{suitePath, draft.OutputRoot, draft.CacheRoot, draft.ScratchRoot, draft.ImageArchiveDir, draft.VolumeRoot} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("literal target is unavailable %q: %v", path, err)
		}
		if trimmed := strings.TrimSpace(path); trimmed != path {
			if _, err := os.Stat(trimmed); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("trimmed target was selected instead of literal path %q: %v", trimmed, err)
			}
		}
	}
}

func TestLiteralAuthFileAndHomeSuffixSurvivePrepareAndBuild(t *testing.T) {
	// Given
	session, draft := testSession(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	authLeaf := "auth.json \t\n"
	authPath := filepath.Join(home, authLeaf)
	writeFixture(t, authPath, `{"tokens":{"access_token":"fixture-token"}}`, 0o600)
	draft.AuthMode = wizard.AuthFile
	draft.AuthValue = "~/" + authLeaf
	expanded, err := expandPath(draft.AuthValue)
	if err != nil {
		t.Fatal(err)
	}
	if expanded != authPath {
		t.Fatalf("home suffix was rewritten: %q", expanded)
	}

	// When
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if run.Executor.AuthFileOverridePath != authPath {
		t.Fatalf("literal auth file changed: %q", run.Executor.AuthFileOverridePath)
	}
	if _, err := os.Stat(strings.TrimSpace(authPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("trimmed auth target was selected: %v", err)
	}
}
