package selections

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

func TestMaterializeDefaultRemotePathReusesSharedPinnedObjectCache(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	repositoryURL := "https://github.com/example/synthetic"
	keyBytes := sha256.Sum256([]byte(repositoryURL + "@" + fixture.commit + "\nrepository-objects"))
	cacheDir := filepath.Join(fixture.cacheRoot, ".remote-repositories", hex.EncodeToString(keyBytes[:]))
	gitDir := filepath.Join(cacheDir, "repository.git")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runSelectionGit(t, filepath.Dir(cacheDir), "clone", "--quiet", "--bare", fixture.repositoryRoot, gitDir)
	runSelectionGit(t, gitDir, "remote", "set-url", "origin", repositoryURL)
	metadata := fmt.Sprintf(`{"schema_version":1,"repo_url":%q,"resolved_commit":%q,"fetched_at":"2024-01-02T00:00:00Z"}`+"\n", repositoryURL, fixture.commit)
	writeSelectionFixtureFile(t, filepath.Join(cacheDir, "metadata.json"), metadata, 0o600)

	// When
	materialized, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(materialized.Suites) != 2 || len(materialized.Lock.Cases) != 2 {
		t.Fatalf("default remote path did not use pinned object cache: %#v", materialized)
	}
	if _, err := os.Stat(filepath.Join(gitDir, "suite-one", "suite.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("shared object cache contains an unnecessary checkout: %v", err)
	}
	reused, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot})
	if err != nil {
		t.Fatal(err)
	}
	if !reused.CacheHit || reused.Lock.SelectedContentSHA256 != materialized.Lock.SelectedContentSHA256 {
		t.Fatal("warm selection cache was not revalidated from the shared pinned object authority")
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
