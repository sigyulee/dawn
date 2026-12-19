package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
)

func TestInspectStorageListsMissingNormalizedPathsWithoutCreatingThem(t *testing.T) {
	// Given
	session, draft := testSession(t)
	root := t.TempDir()
	draft.OutputRoot = filepath.Join(root, "output")
	draft.CacheRoot = filepath.Join(root, "cache")
	draft.ScratchRoot = filepath.Join(root, "scratch")
	draft.ImageArchiveDir = filepath.Join(root, "archive")
	draft.VolumeRoot = filepath.Join(root, "volume")

	// When
	inspection, err := session.InspectStorage(draft.Basics)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.Paths) != 5 || len(inspection.Missing) != 5 {
		t.Fatalf("unexpected storage inspection: %#v", inspection)
	}
	for _, storage := range inspection.Missing {
		if !filepath.IsAbs(storage.ResolvedPath) {
			t.Fatalf("storage path was not normalized: %#v", storage)
		}
		if _, err := os.Stat(storage.ResolvedPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("read-only inspection created %s: %v", storage.ResolvedPath, err)
		}
	}
}

func TestInspectStorageRejectsFileWithActionablePathError(t *testing.T) {
	// Given
	session, draft := testSession(t)
	filePath := filepath.Join(t.TempDir(), "output-file")
	writeFixture(t, filePath, "not a directory", 0o600)
	draft.OutputRoot = filePath

	// When
	_, err := session.InspectStorage(draft.Basics)

	// Then
	var pathError *PathError
	if !errors.As(err, &pathError) || pathError.Resource != ResourceOutput || pathError.RawPath != filePath || pathError.ResolvedPath != filePath || pathError.SuggestedRecovery != RecoveryChangePath {
		t.Fatalf("file-not-directory error is not actionable: %#v / %v", pathError, err)
	}
}

func TestPrepareMissingSuiteReturnsRawResolvedPathBeforeDocker(t *testing.T) {
	// Given
	session, draft := testSession(t)
	raw := filepath.Join(".", "missing-suite")
	draft.Suites = []string{raw}
	session.config.DockerBinary = "/docker-must-not-run"

	// When
	_, err := session.Prepare(context.Background(), draft.Basics, nil)

	// Then
	var pathError *PathError
	if !errors.As(err, &pathError) || pathError.Resource != ResourceSuite || pathError.RawPath != raw || !filepath.IsAbs(pathError.ResolvedPath) || pathError.SuggestedRecovery != RecoveryChooseSuite {
		t.Fatalf("missing suite path is not actionable: %#v / %v", pathError, err)
	}
}

func TestPrepareMissingAuthFileReturnsRawResolvedPath(t *testing.T) {
	// Given
	session, draft := testSession(t)
	raw := filepath.Join(".", "missing-auth.json")
	draft.AuthMode = wizard.AuthFile
	draft.AuthValue = raw

	// When
	_, err := session.Prepare(context.Background(), draft.Basics, nil)

	// Then
	var pathError *PathError
	if !errors.As(err, &pathError) || pathError.Resource != ResourceAuthFile || pathError.RawPath != raw || !filepath.IsAbs(pathError.ResolvedPath) || pathError.SuggestedRecovery != RecoveryChooseFile {
		t.Fatalf("missing auth path is not actionable: %#v / %v", pathError, err)
	}
}

func TestPrepareMissingSelectionPackReturnsRecoveryBeforeDocker(t *testing.T) {
	// Given
	session, draft := testSession(t)
	rawPath := filepath.Join(t.TempDir(), "missing-selection.json")
	draft.Suites = []string{"selection::" + rawPath + "#small"}
	session.config.DockerBinary = "/docker-must-not-run"

	// When
	_, err := session.Prepare(context.Background(), draft.Basics, nil)

	// Then
	var pathError *PathError
	var validationError *selections.ValidationError
	if !errors.As(err, &pathError) || !errors.As(err, &validationError) || pathError.Resource != ResourceSelection || pathError.RawPath != rawPath || pathError.ResolvedPath == "" || pathError.SuggestedRecovery != RecoveryImport {
		t.Fatalf("missing selection pack error is not actionable: %#v / %v", pathError, err)
	}
}
