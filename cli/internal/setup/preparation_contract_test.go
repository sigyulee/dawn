package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/sourcehash"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestBuildRetainsPreparationWhenOnlyRuntimeBasicsChange(t *testing.T) {
	// Given
	session, draft := testSession(t)
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	runtimeRoot := t.TempDir()
	draft.Name = "runtime-renamed"
	draft.OutputRoot = filepath.Join(runtimeRoot, "new-output")
	draft.VolumeRoot = filepath.Join(runtimeRoot, "new-volume")
	draft.Model = "custom/runtime-model"
	draft.Effort = "medium"
	draft.Samples = 2
	draft.TimeoutSeconds = 91
	draft.RetryCount = 0

	// When
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if run.Name != "runtime-renamed" || run.OutputRoot != draft.OutputRoot || run.Executor.VolumeRoot != draft.VolumeRoot {
		t.Fatalf("runtime-only basics were not applied: %#v", run)
	}
	for _, path := range []string{draft.OutputRoot, draft.VolumeRoot} {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Fatalf("changed runtime storage was not created: %s / %v", path, err)
		}
	}
	if run.PreparationTimings == nil || run.PreparationTimings.SourceMilliseconds == nil || run.PreparationTimings.ImageMilliseconds == nil {
		t.Fatal("source/image preparation timing metadata is unavailable")
	}
}

func TestBuildRejectsChangedCanonicalPreparationKey(t *testing.T) {
	// Given
	session, draft := testSession(t)
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft.CacheRoot = filepath.Join(t.TempDir(), "other-cache")

	// When
	_, err = session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err == nil || !strings.Contains(err.Error(), "prepare") {
		t.Fatalf("changed preparation key reused old preparation: %v", err)
	}
}

func TestBuildExposesOracleOnlyInOracleMode(t *testing.T) {
	// Given
	session, draft := testSession(t)
	writeFixture(t, filepath.Join(draft.Suites[0], "cases", "case-one", "oracle", "solve.sh"), "#!/bin/sh\ntrue\n", 0o700)
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}

	// When
	full, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
	if err != nil {
		t.Fatal(err)
	}
	draft.ExecutionMode = "dry_run"
	dry, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
	if err != nil {
		t.Fatal(err)
	}
	draft.ExecutionMode = "oracle_run"
	oracle, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if full.Bundle.ResolvedSnapshot.Cases[0].OracleAssets != nil || dry.Bundle.ResolvedSnapshot.Cases[0].OracleAssets != nil {
		t.Fatal("normal bundle exposed optional oracle bytes")
	}
	if full.Bundle.ResolvedSnapshot.Cases[0].Provenance.OracleSHA256 != "" || dry.Bundle.ResolvedSnapshot.Cases[0].Provenance.OracleSHA256 != "" {
		t.Fatal("normal bundle exposed review-only oracle metadata")
	}
	if oracle.Bundle.ResolvedSnapshot.Cases[0].OracleAssets == nil {
		t.Fatal("oracle run lost required oracle bytes")
	}
	if oracle.Bundle.ResolvedSnapshot.Cases[0].Provenance.OracleSHA256 == "" {
		t.Fatal("oracle run lost oracle provenance")
	}
}

func TestPrepareUnknownSelectionSetFailsBeforeDocker(t *testing.T) {
	// Given
	session, draft := testSession(t)
	manifestPath := filepath.Join(t.TempDir(), "selection.json")
	writeFixture(t, manifestPath, `{"schema_version":1,"source":{"repository":"example/synthetic","commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"sets":{"known":{"purpose":"fixture","n_tasks":1}},"tasks":[{"id":"case-one","suite":"suite-one","sets":["known"],"evidence_files":[]}]}`, 0o600)
	draft.Suites = []string{"selection::" + manifestPath + "#missing"}
	session.config.DockerBinary = "/docker-must-not-run"

	// When
	_, err := session.Prepare(context.Background(), draft.Basics, nil)

	// Then
	var validationError *selections.ValidationError
	if !errors.As(err, &validationError) || validationError.Code != selections.ErrUnknownSet {
		t.Fatalf("unknown set was not rejected structurally: %v", err)
	}
}

func TestPrepareSelectionSourcePersistsLockIntoBundle(t *testing.T) {
	// Given
	session, draft := testSession(t)
	selectionRoot, suitePath, lock := setupSelectionMaterializationFixture(t)
	draft.Suites = []string{"selection::/fixture/selection.json#small"}
	rawSelection := draft.Suites[0]
	session.config.MaterializeSelection = func(_ context.Context, input selections.MaterializeInput) (selections.MaterializedSelection, error) {
		if input.Source != rawSelection || input.CacheRoot == "" {
			t.Fatalf("selection materializer received wrong input: %#v", input)
		}
		git := &runbundle.SuiteGitRef{RepoURL: lock.Source.RepositoryURL, ResolvedCommit: lock.Source.Revision, Subdir: "first"}
		return selections.MaterializedSelection{Root: selectionRoot, Suites: []selections.MaterializedSuite{{Name: "first", Path: suitePath, Git: git}}, Lock: lock}, nil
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
	if len(run.Bundle.Source.Selections) != 1 || run.Bundle.Source.Selections[0].Cases[0].TaskContentFingerprintSHA256 == "" {
		t.Fatal("selection lock and compiled identity were not persisted in bundle")
	}
	if run.Bundle.ResolvedSnapshot.Cases[0].CaseID != "case-one" {
		t.Fatal("selection changed execution case ID")
	}
}

func TestBuildUsesCanonicalSuitePathForPreparationKey(t *testing.T) {
	// Given
	session, draft := testSession(t)
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	suitePath := draft.Suites[0]
	draft.Suites[0] = suitePath + string(os.PathSeparator) + ".." + string(os.PathSeparator) + filepath.Base(suitePath)

	// When
	_, err = session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err != nil {
		t.Fatalf("equivalent normalized suite path invalidated preparation: %v", err)
	}
}

func TestPrepareRejectsDuplicateSelectedCaseBeforeDocker(t *testing.T) {
	// Given
	session, draft := testSession(t)
	selectionRoot, suitePath, lock := setupSelectionMaterializationFixture(t)
	draft.Suites = []string{"selection::/fixture/selection.json#small"}
	session.config.MaterializeSelection = func(context.Context, selections.MaterializeInput) (selections.MaterializedSelection, error) {
		git := &runbundle.SuiteGitRef{RepoURL: lock.Source.RepositoryURL, ResolvedCommit: lock.Source.Revision, Subdir: "first"}
		suite := selections.MaterializedSuite{Name: "first", Path: suitePath, Git: git}
		return selections.MaterializedSelection{Root: selectionRoot, Suites: []selections.MaterializedSuite{suite, suite}, Lock: lock}, nil
	}
	session.config.DockerBinary = "/docker-must-not-run"

	// When
	_, err := session.Prepare(context.Background(), draft.Basics, nil)

	// Then
	if err == nil || !strings.Contains(err.Error(), "duplicate selected case") {
		t.Fatalf("duplicate selected case reached Docker preparation: %v", err)
	}
}

func TestReturnedSelectionProvenanceCannotMutateStoredPreparation(t *testing.T) {
	// Given
	session, draft := testSession(t)
	selectionRoot, suitePath, lock := setupSelectionMaterializationFixture(t)
	draft.Suites = []string{"selection::/fixture/selection.json#small"}
	session.config.MaterializeSelection = func(context.Context, selections.MaterializeInput) (selections.MaterializedSelection, error) {
		git := &runbundle.SuiteGitRef{RepoURL: lock.Source.RepositoryURL, ResolvedCommit: lock.Source.Revision, Subdir: "first"}
		return selections.MaterializedSelection{Root: selectionRoot, Suites: []selections.MaterializedSuite{{Name: "first", Path: suitePath, Git: git}}, Lock: lock}, nil
	}
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := wizard.Result{Draft: draft, Prepared: prepared}
	first, err := session.Build(context.Background(), result)
	if err != nil {
		t.Fatal(err)
	}
	first.Bundle.Source.Selections[0].Cases[0].CaseID = "mutated"
	first.Bundle.Source.Suites[0].Git.Subdir = "mutated"
	first.Bundle.Source.Suites[0].Provenance.Revision = strings.Repeat("e", 40)
	first.Bundle.ResolvedSnapshot.Cases[0].Provenance.OriginalCaseID = "mutated"

	// When
	second, err := session.Build(context.Background(), result)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if second.Bundle.Source.Selections[0].Cases[0].CaseID != "case-one" || second.Bundle.Source.Suites[0].Git.Subdir != "first" || second.Bundle.Source.Suites[0].Provenance.Revision != lock.Source.Revision || second.Bundle.ResolvedSnapshot.Cases[0].Provenance.OriginalCaseID != "case-one" {
		t.Fatal("returned selection provenance mutated stored preparation")
	}
	if err := runbundle.Validate(second.Bundle); err != nil {
		t.Fatalf("isolated rebuilt bundle is invalid: %v", err)
	}
}

func setupSelectionMaterializationFixture(t *testing.T) (string, string, runbundle.SelectionLock) {
	t.Helper()
	selectionRoot := t.TempDir()
	suitePath := createSuite(t, filepath.Join(selectionRoot, "suites"), "first")
	caseDigest, err := sourcehash.Tree(context.Background(), filepath.Join(suitePath, "cases", "case-one"))
	if err != nil {
		t.Fatal(err)
	}
	selectedDigest, err := sourcehash.Tree(context.Background(), filepath.Join(selectionRoot, "suites"))
	if err != nil {
		t.Fatal(err)
	}
	lock := runbundle.SelectionLock{
		SchemaVersion: runbundle.SelectionLockSchemaVersionV1,
		Name:          "fixture",
		SetName:       "small",
		Source: runbundle.SourceProvenance{
			Kind: runbundle.SourceProvenanceGit, RepositoryURL: "https://github.com/example/synthetic", Revision: strings.Repeat("a", 40),
		},
		ManifestSHA256: strings.Repeat("b", 64), SelectedContentSHA256: selectedDigest,
		Cases: []runbundle.SelectionCase{{Suite: "first", CaseID: "case-one", ContentSHA256: caseDigest}},
	}
	return selectionRoot, suitePath, lock
}
