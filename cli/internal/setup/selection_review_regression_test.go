package setup

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func TestSelectionBuildAcceptsActualPreparedImageIdentity(t *testing.T) {
	// Given
	session, draft := testSession(t)
	selectionRoot, suitePath, lock := setupSelectionMaterializationFixture(t)
	draft.Suites = []string{"selection::/fixture/selection.json#small"}
	session.config.MaterializeSelection = func(context.Context, selections.MaterializeInput) (selections.MaterializedSelection, error) {
		git := &runbundle.SuiteGitRef{RepoURL: lock.Source.RepositoryURL, ResolvedCommit: lock.Source.Revision, Subdir: "first"}
		return selections.MaterializedSelection{Root: selectionRoot, Suites: []selections.MaterializedSuite{{Name: "first", Path: suitePath, Git: git}}, Lock: lock}, nil
	}
	session.config.PrepareImages = func(_ context.Context, _ localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		for index := range cases {
			cases[index].TargetPlatform = platform.TargetAuto
			cases[index].PreparedImageID = "sha256:" + strings.Repeat("b", 64)
			cases[index].ResolvedImageDigest = "alpine@sha256:" + strings.Repeat("c", 64)
			cases[index].ImagePlatform = platform.PlatformLinuxARM64
		}
		return cases, nil
	}
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}

	// When
	result, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err != nil {
		t.Fatalf("selection build rejected actual prepared image identity: %v", err)
	}
	if err := runbundle.Validate(result.Bundle); err != nil {
		t.Fatalf("selection bundle with actual image identity is invalid: %v", err)
	}
	bundleCase := result.Bundle.ResolvedSnapshot.Cases[0]
	selectedCase := result.Bundle.Source.Selections[0].Cases[0]
	if bundleCase.Provenance.Protocol.ImagePlatform != platform.PlatformLinuxARM64 || bundleCase.Provenance.Protocol.ResolvedImageDigest != "alpine@sha256:"+strings.Repeat("c", 64) {
		t.Fatalf("actual image protocol was not retained: %#v", bundleCase.Provenance.Protocol)
	}
	if selectedCase.ProtocolFingerprintSHA256 != bundleCase.Provenance.ProtocolFingerprintSHA256 || selectedCase.TaskContentFingerprintSHA256 != bundleCase.Provenance.TaskContentFingerprintSHA256 {
		t.Fatal("selection lock was not rebound to actual case identities")
	}
	if lock.Cases[0].ProtocolFingerprintSHA256 != "" || lock.Cases[0].TaskContentFingerprintSHA256 != "" {
		t.Fatal("cached source lock was mutated during in-memory rebind")
	}
}

func TestResolveSuiteInputsKeepsPackPathAfterMaterializationFailure(t *testing.T) {
	// Given
	session, draft := testSession(t)
	rawPath := filepath.Join(".", "fixtures", "selection.json")
	rawSource := "selection::" + rawPath + "#small"
	draft.Suites = []string{rawSource}
	normalized, err := session.normalizeBasics(draft.Basics)
	if err != nil {
		t.Fatal(err)
	}
	session.config.MaterializeSelection = func(context.Context, selections.MaterializeInput) (selections.MaterializedSelection, error) {
		return selections.MaterializedSelection{}, &selections.MaterializationError{
			Code: selections.ErrMissingCase, Suite: "smoke", CaseID: "missing",
			Path: "smoke/cases/missing", Detail: "selected case directory is missing",
		}
	}
	expectedResolved, err := filepath.Abs(rawPath)
	if err != nil {
		t.Fatal(err)
	}

	// When
	_, _, err = session.resolveSuiteInputs(context.Background(), sourceResolution{
		raw: draft.Basics, normalized: normalized, report: func(string, string) {},
	})

	// Then
	var pathError *PathError
	if !errors.As(err, &pathError) {
		t.Fatalf("materialization failure did not produce PathError: %v", err)
	}
	if pathError.RawPath != rawPath || pathError.ResolvedPath != expectedResolved {
		t.Fatalf("selection path context lost: raw=%q resolved=%q, want raw=%q resolved=%q", pathError.RawPath, pathError.ResolvedPath, rawPath, expectedResolved)
	}
}
