package selections

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/cli/internal/sourcehash"
)

func TestMaterializeRejectsForgedCacheAndLockAgainstPinnedAuthority(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	input := MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot}
	materialized, err := Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	suiteOne := materializedSuitePath(t, materialized.Suites, "suite-one")
	testPath := filepath.Join(suiteOne, "cases", "keep", "tests", "test.sh")
	if err := os.WriteFile(testPath, []byte("#!/bin/sh\nprintf 'forged grader'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rewriteSelectionLockForCurrentCache(t, materialized)

	// When
	_, err = Materialize(context.Background(), input)

	// Then
	var materializationError *MaterializationError
	if !errors.As(err, &materializationError) || materializationError.Code != ErrStaleCache {
		t.Fatalf("self-consistent cache and lock forgery was accepted without pinned authority: %v", err)
	}
	if materializationError.RawPath != fixture.packPath || materializationError.ResolvedPath != fixture.packPath {
		t.Fatalf("cache authority error lost pack path context: %#v", materializationError)
	}
}

func TestMaterializeRejectsForgedNonEvidenceCommonAssetAndLock(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	input := MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot}
	materialized, err := Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	commonPath := filepath.Join(materializedSuitePath(t, materialized.Suites, "suite-one"), "tools", "common.py")
	if err := os.WriteFile(commonPath, []byte("FORGED = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rewriteSelectionLockForCurrentCache(t, materialized)

	// When
	_, err = Materialize(context.Background(), input)

	// Then
	var materializationError *MaterializationError
	if !errors.As(err, &materializationError) || materializationError.Code != ErrStaleCache {
		t.Fatalf("non-evidence common asset forgery was accepted: %v", err)
	}
}

func TestMaterializeRejectsCorruptPinnedGitAuthority(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	objectID := stringSelectionGit(t, fixture.repositoryRoot, "rev-parse", fixture.commit+":suite-one/cases/keep/tests/test.sh")
	objectPath := filepath.Join(fixture.repositoryRoot, ".git", "objects", objectID[:2], objectID[2:])
	if err := os.Chmod(objectPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(objectPath, []byte("corrupt Git object"), 0o444); err != nil {
		t.Fatal(err)
	}

	// When
	_, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})

	// Then
	var materializationError *MaterializationError
	if !errors.As(err, &materializationError) || materializationError.Code != ErrContentHashMismatch {
		t.Fatalf("corrupt pinned Git authority was not rejected: %v", err)
	}
}

func rewriteSelectionLockForCurrentCache(t *testing.T, materialized MaterializedSelection) {
	t.Helper()
	lock := materialized.Lock
	var err error
	lock.SelectedContentSHA256, err = sourcehash.Tree(context.Background(), filepath.Join(materialized.Root, "suites"))
	if err != nil {
		t.Fatal(err)
	}
	for index := range lock.Cases {
		caseRoot := filepath.Join(materialized.Root, "suites", filepath.FromSlash(lock.Cases[index].Suite), "cases", lock.Cases[index].CaseID)
		lock.Cases[index].ContentSHA256, err = sourcehash.Tree(context.Background(), caseRoot)
		if err != nil {
			t.Fatal(err)
		}
	}
	body, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(materialized.LockPath, append(body, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}
