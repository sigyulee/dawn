package compiler

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/sourcehash"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestPrepareSuitesRecordsHonestLocalContentProvenance(t *testing.T) {
	// Given
	root := t.TempDir()
	createSuiteWithCases(t, root, []string{"repo-build"})
	writeFile(t, filepath.Join(root, "tools", "grader.py"), "print('fixture')\n")

	// When
	prepared, err := PrepareSuitesContext(context.Background(), []SuiteInput{{Path: root}}, runbundle.ExecutionModeFull, nil)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Sources) != 1 || prepared.Sources[0].Provenance == nil {
		t.Fatal("suite source provenance is missing")
	}
	source := *prepared.Sources[0].Provenance
	if source.Kind != runbundle.SourceProvenanceLocal || source.ContentSHA256 == "" {
		t.Fatalf("local suite did not receive a full-content identity: %#v", source)
	}
	if source.RepositoryURL != "" || source.Revision != "" {
		t.Fatalf("local suite claimed fake repository metadata: %#v", source)
	}
	if prepared.Cases[0].Provenance == nil || prepared.Cases[0].Provenance.Source != source {
		t.Fatal("case provenance is not bound to its local source")
	}
	if err := runbundle.ValidateCases(prepared.Cases, runbundle.ExecutionModeFull); err != nil {
		t.Fatalf("generated provenance does not bind to bundled assets: %v", err)
	}
}

func TestLocalSourceContentIdentityIsPathIndependentAndByteSensitive(t *testing.T) {
	// Given
	root := t.TempDir()
	firstPath := filepath.Join(root, "first")
	secondPath := filepath.Join(root, "second")
	createSuiteWithCases(t, firstPath, []string{"repo-build"})
	createSuiteWithCases(t, secondPath, []string{"repo-build"})
	first, err := PrepareSuitesContext(context.Background(), []SuiteInput{{Path: firstPath}}, runbundle.ExecutionModeFull, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PrepareSuitesContext(context.Background(), []SuiteInput{{Path: secondPath}}, runbundle.ExecutionModeFull, nil)
	if err != nil {
		t.Fatal(err)
	}

	// When
	writeFile(t, filepath.Join(secondPath, "tools", "changed.txt"), "new bytes\n")
	changed, err := PrepareSuitesContext(context.Background(), []SuiteInput{{Path: secondPath}}, runbundle.ExecutionModeFull, nil)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	firstHash := first.Sources[0].Provenance.ContentSHA256
	if firstHash != second.Sources[0].Provenance.ContentSHA256 {
		t.Fatal("local machine path changed identical source identity")
	}
	if firstHash == changed.Sources[0].Provenance.ContentSHA256 {
		t.Fatal("changed local source bytes did not change full-content identity")
	}
}

func TestPrepareSuitesPreservesSelectionLockAndOriginalExecutionID(t *testing.T) {
	// Given
	selectionRoot, root, lock := createCompilerSelectionFixture(t)
	git := &runbundle.SuiteGitRef{RepoURL: lock.Source.RepositoryURL, ResolvedCommit: lock.Source.Revision, Subdir: "smoke"}

	// When
	prepared, err := PrepareSuitesContext(context.Background(), []SuiteInput{{Path: root, Git: git, Selection: &lock, SelectionRoot: selectionRoot}}, runbundle.ExecutionModeFull, nil)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Selections) != 1 || prepared.Selections[0].SetName != "small" {
		t.Fatal("selection lock was not preserved")
	}
	if prepared.Cases[0].CaseID != "repo-build" || prepared.Cases[0].OriginalCaseID != "repo-build" {
		t.Fatalf("selection changed the execution ID: %#v", prepared.Cases[0])
	}
	if prepared.Cases[0].Provenance == nil || prepared.Cases[0].Provenance.OriginalSuite != "smoke" {
		t.Fatal("selection case provenance was not preserved")
	}
	selected := prepared.Selections[0].Cases[0]
	if selected.TaskContentFingerprintSHA256 != prepared.Cases[0].Provenance.TaskContentFingerprintSHA256 || selected.ProtocolFingerprintSHA256 != prepared.Cases[0].Provenance.ProtocolFingerprintSHA256 {
		t.Fatal("bundle selection lock was not bound to compiled task/protocol identity")
	}
}

func TestPrepareSuitesRejectsDuplicateSelectedCaseBeforeCompilation(t *testing.T) {
	// Given
	selectionRoot, root, lock := createCompilerSelectionFixture(t)
	git := &runbundle.SuiteGitRef{RepoURL: lock.Source.RepositoryURL, ResolvedCommit: lock.Source.Revision, Subdir: "smoke"}
	starts := 0

	// When
	_, err := PrepareSuitesContext(context.Background(), []SuiteInput{{Path: root, Git: git, Selection: &lock, SelectionRoot: selectionRoot}, {Path: root, Git: git, Selection: &lock, SelectionRoot: selectionRoot}}, runbundle.ExecutionModeFull, func(progress CompileProgress) {
		if progress.Stage == CompileStageCaseStart {
			starts++
		}
	})

	// Then
	if err == nil || !strings.Contains(err.Error(), "duplicate selected case") || starts != 0 {
		t.Fatalf("duplicate selection reached compilation: starts=%d err=%v", starts, err)
	}
}

func TestRebindSelectionFingerprintsRejectsTaskContentChange(t *testing.T) {
	// Given
	selectionRoot, suitePath, lock := createCompilerSelectionFixture(t)
	git := &runbundle.SuiteGitRef{RepoURL: lock.Source.RepositoryURL, ResolvedCommit: lock.Source.Revision, Subdir: "smoke"}
	prepared, err := PrepareSuitesContext(context.Background(), []SuiteInput{{Path: suitePath, Git: git, Selection: &lock, SelectionRoot: selectionRoot}}, runbundle.ExecutionModeFull, nil)
	if err != nil {
		t.Fatal(err)
	}
	changedCases := append([]runbundle.Case(nil), prepared.Cases...)
	changedCases[0].InitialPrompt = "changed task content"
	previous := changedCases[0].Provenance
	changedProvenance, err := runbundle.NewCaseProvenance(runbundle.CaseProvenanceInput{
		Case: changedCases[0], Source: previous.Source, OriginalSuite: previous.OriginalSuite,
		OriginalCaseID: previous.OriginalCaseID, AdapterVersion: previous.AdapterVersion, OracleSHA256: previous.OracleSHA256,
	})
	if err != nil {
		t.Fatal(err)
	}
	changedCases[0].Provenance = &changedProvenance

	// When
	_, err = RebindSelectionFingerprints(prepared.Selections, changedCases)

	// Then
	if err == nil || !strings.Contains(err.Error(), "changed task content") {
		t.Fatalf("task-content change was accepted as protocol-only rebind: %v", err)
	}
}

func createCompilerSelectionFixture(t *testing.T) (string, string, runbundle.SelectionLock) {
	t.Helper()
	selectionRoot := t.TempDir()
	suitePath := filepath.Join(selectionRoot, "suites", "smoke")
	createSuiteWithCases(t, suitePath, []string{"repo-build"})
	caseDigest, err := sourcehash.Tree(context.Background(), filepath.Join(suitePath, "cases", "repo-build"))
	if err != nil {
		t.Fatal(err)
	}
	selectedDigest, err := sourcehash.Tree(context.Background(), filepath.Join(selectionRoot, "suites"))
	if err != nil {
		t.Fatal(err)
	}
	lock := runbundle.SelectionLock{
		SchemaVersion:  runbundle.SelectionLockSchemaVersionV1,
		Name:           "fixture",
		SetName:        "small",
		Source:         runbundle.SourceProvenance{Kind: runbundle.SourceProvenanceGit, RepositoryURL: "https://github.com/example/suites", Revision: strings.Repeat("a", 40)},
		ManifestSHA256: strings.Repeat("b", 64), SelectedContentSHA256: selectedDigest,
		Cases: []runbundle.SelectionCase{{Suite: "smoke", CaseID: "repo-build", ContentSHA256: caseDigest}},
	}
	return selectionRoot, suitePath, lock
}
