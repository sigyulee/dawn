package setup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestPreparationBuildEmitsInspectableEvidenceArtifacts(t *testing.T) {
	// Given
	artifactRoot := t.TempDir()
	if err := os.MkdirAll(artifactRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	session, draft := testSession(t)
	writeFixture(t, filepath.Join(draft.Suites[0], "cases", "case-one", "oracle", "solve.sh"), "#!/bin/sh\ntrue\n", 0o700)
	inspectionBasics := draft.Basics
	inspectionBasics.OutputRoot = filepath.Join(artifactRoot, "storage-preflight", "output")
	inspectionBasics.CacheRoot = filepath.Join(artifactRoot, "storage-preflight", "cache")
	inspectionBasics.ScratchRoot = filepath.Join(artifactRoot, "storage-preflight", "scratch")
	inspection, err := session.InspectStorage(inspectionBasics)
	if err != nil {
		t.Fatal(err)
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
	bundleBody, err := json.MarshalIndent(run.Bundle, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bundleBody), "test-selected-key") || run.Bundle.ResolvedSnapshot.Cases[0].OracleAssets != nil || run.Bundle.ResolvedSnapshot.Cases[0].Provenance.OracleSHA256 != "" {
		t.Fatal("full bundle persisted credentials or oracle data")
	}
	inspectionBody, err := json.MarshalIndent(inspection, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactRoot, "bundle-full.json"), append(bundleBody, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactRoot, "storage-inspection.json"), append(inspectionBody, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	timingBody, err := json.MarshalIndent(run.PreparationTimings, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactRoot, "preparation-timings.json"), append(timingBody, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("setup evidence artifacts: %s", artifactRoot)
}

func TestSelectionBuildEmitsInspectableEvidenceArtifact(t *testing.T) {
	// Given
	artifactRoot := t.TempDir()
	if err := os.MkdirAll(artifactRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	session, draft := testSession(t)
	selectionRoot, suitePath, lock := setupSelectionMaterializationFixture(t)
	draft.Suites = []string{"selection::/fixture/selection.json#small"}
	session.config.MaterializeSelection = func(context.Context, selections.MaterializeInput) (selections.MaterializedSelection, error) {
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
		t.Fatal("selection bundle does not contain bound selection identity")
	}
	body, err := json.MarshalIndent(run.Bundle, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "test-selected-key") {
		t.Fatal("selection bundle contains credential material")
	}
	path := filepath.Join(artifactRoot, "bundle-selection.json")
	if err := os.WriteFile(path, append(body, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("selection bundle evidence artifact: %s", path)
}
