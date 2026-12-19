package selections

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestMaterializedSelectionCompilesSelectedCasesWithBoundIdentity(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	materialized, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})
	if err != nil {
		t.Fatal(err)
	}
	inputs := make([]compiler.SuiteInput, 0, len(materialized.Suites))
	for _, suite := range materialized.Suites {
		inputs = append(inputs, compiler.SuiteInput{Path: suite.Path, Git: suite.Git, Selection: &materialized.Lock, SelectionRoot: materialized.Root})
	}

	// When
	prepared, err := compiler.PrepareSuitesContext(context.Background(), inputs, runbundle.ExecutionModeFull, nil)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Cases) != 2 || prepared.Cases[0].OriginalCaseID != "keep" || prepared.Cases[1].OriginalCaseID != "second" {
		t.Fatalf("compiled materialization changed selected cases: %#v", prepared.Cases)
	}
	if len(prepared.Selections) != 1 || prepared.Selections[0].Cases[0].TaskContentFingerprintSHA256 == "" {
		t.Fatal("compiled materialization lost selection identity")
	}
	if err := runbundle.ValidateCases(prepared.Cases, runbundle.ExecutionModeFull); err != nil {
		t.Fatalf("materialized task assets failed bundle validation: %v", err)
	}
}

func TestCompilerRejectsMaterializedSelectionChangedAfterLock(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	materialized, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(materialized.Suites[0].Path, "cases", "keep", "prompt.md"), []byte("changed after lock\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := make([]compiler.SuiteInput, 0, len(materialized.Suites))
	for _, suite := range materialized.Suites {
		inputs = append(inputs, compiler.SuiteInput{Path: suite.Path, Git: suite.Git, Selection: &materialized.Lock, SelectionRoot: materialized.Root})
	}

	// When
	_, err = compiler.PrepareSuitesContext(context.Background(), inputs, runbundle.ExecutionModeFull, nil)

	// Then
	if err == nil || !strings.Contains(err.Error(), "selected content hash") {
		t.Fatalf("changed materialized selection reached compilation: %v", err)
	}
}

func TestSelectionReadsPinnedObjectsFromLocalCheckout(t *testing.T) {
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	body, err := os.ReadFile(fixture.packPath)
	if err != nil {
		t.Fatal(err)
	}
	pack := filepath.Join(fixture.repositoryRoot, "inputs", "selection.json")
	writeSelectionFixtureFile(t, pack, string(body), 0600)
	input := MaterializeInput{Source: "selection::" + pack + "#small", CacheRoot: fixture.cacheRoot}
	cold, err := Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	warm, err := Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(cold.Suites) != 2 || len(cold.Lock.Cases) != 2 || !warm.CacheHit || cold.Lock.SelectedContentSHA256 != warm.Lock.SelectedContentSHA256 {
		t.Fatal("local selection changed across cache reads")
	}
}

func TestSelectionWithoutLocalCheckoutFails(t *testing.T) {
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(filepath.Dir(fixture.packPath)))
	_, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot})
	var materializationErr *MaterializationError
	if !errors.As(err, &materializationErr) || materializationErr.Code != ErrRepositoryMismatch {
		t.Fatalf("missing checkout: %v", err)
	}
}

func TestSelectionDisablesGitTransport(t *testing.T) {
	env := strings.Join(gitEnvironment(), "\n") + "\n"
	for _, want := range []string{"GIT_NO_LAZY_FETCH=1\n", "GIT_ALLOW_PROTOCOL=\n"} {
		if !strings.Contains(env, want) {
			t.Fatalf("missing setting %q", want)
		}
	}
	if _, err := NormalizeSource("selection::https://example.invalid/select.json#demo"); err == nil {
		t.Fatal("URL used as a local selection pack")
	}
}

func TestMaterializedSelectionEmitsInspectableEvidenceArtifact(t *testing.T) {
	// Given
	artifactRoot := t.TempDir()
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	input := MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: filepath.Join(artifactRoot, "cache"), RepositoryRoot: fixture.repositoryRoot}

	// When
	coldStarted := time.Now()
	materialized, err := Materialize(context.Background(), input)
	coldDuration := time.Since(coldStarted)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	warmStarted := time.Now()
	reused, err := Materialize(context.Background(), input)
	warmDuration := time.Since(warmStarted)
	if err != nil {
		t.Fatal(err)
	}
	if !reused.CacheHit || reused.Lock.SelectedContentSHA256 != materialized.Lock.SelectedContentSHA256 {
		t.Fatal("warm cache did not pass independent pinned-authority validation")
	}
	receipt := struct {
		LockPath              string   `json:"lock_path"`
		ManifestSHA256        string   `json:"manifest_sha256"`
		SelectedContentSHA256 string   `json:"selected_content_sha256"`
		Suites                []string `json:"suites"`
		CaseCount             int      `json:"case_count"`
		ColdMaterializeMS     int64    `json:"cold_materialize_ms"`
		WarmAuthorityCheckMS  int64    `json:"warm_authority_check_ms"`
	}{LockPath: materialized.LockPath, ManifestSHA256: materialized.Lock.ManifestSHA256, SelectedContentSHA256: materialized.Lock.SelectedContentSHA256, CaseCount: len(materialized.Lock.Cases), ColdMaterializeMS: coldDuration.Milliseconds(), WarmAuthorityCheckMS: warmDuration.Milliseconds()}
	for _, suite := range materialized.Suites {
		receipt.Suites = append(receipt.Suites, suite.Name)
	}
	body, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(artifactRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(artifactRoot, "resolver-receipt.json")
	if err := os.WriteFile(receiptPath, append(body, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("selection evidence artifact: %s", receiptPath)
}
