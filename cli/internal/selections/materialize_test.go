package selections

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestMaterializeCopiesCommittedSelectedCasesAndCommonAssetsByteExactly(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	source := "selection::" + fixture.packPath + "#small"

	// When
	result, err := Materialize(context.Background(), MaterializeInput{Source: source, CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if result.CacheHit || len(result.Suites) != 2 || len(result.Lock.Cases) != 2 {
		t.Fatalf("wrong materialization result: %#v", result)
	}
	suiteOne := materializedSuitePath(t, result.Suites, "suite-one")
	assertSelectionFileBytes(t, filepath.Join(suiteOne, "preamble-prompt.md"), "exact preamble\n\n")
	assertSelectionFileBytes(t, filepath.Join(suiteOne, "tools", "common.py"), "COMMON = 'exact'\n")
	assertSelectionFileBytes(t, filepath.Join(suiteOne, "tools", "danger.py"), "open("+strconv.Quote(fixture.markerPath)+", 'w').write('bad')\n")
	assertSelectionFileBytes(t, filepath.Join(suiteOne, "cases", "keep", "prompt.md"), "committed prompt\n")
	assertSelectionFileBytes(t, filepath.Join(suiteOne, "cases", "keep", "tests", "data.txt"), "exact test data\n")
	assertSelectionFileBytes(t, filepath.Join(suiteOne, "cases", "keep", "env", "environment.txt"), "exact env bytes\n")
	assertSelectionFileBytes(t, filepath.Join(suiteOne, "cases", "keep", "oracle", "solve.sh"), "#!/bin/sh\nprintf 'oracle bytes'\n")
	if _, err := os.Stat(filepath.Join(suiteOne, "cases", "drop")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unselected case was materialized: %v", err)
	}
	if _, err := os.Stat(filepath.Join(suiteOne, "cases", "keep", "untracked.py")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("uncommitted source entered materialization: %v", err)
	}
	if _, err := os.Stat(fixture.markerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source script was executed: %v", err)
	}
	suiteTOML, err := os.ReadFile(filepath.Join(suiteOne, "suite.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(suiteTOML), "keep") || strings.Contains(string(suiteTOML), "drop") || !strings.Contains(string(suiteTOML), "preserved metadata") {
		t.Fatalf("suite metadata was not reduced safely: %s", suiteTOML)
	}
	lockBody, err := os.ReadFile(result.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(lockBody), fixture.repositoryRoot) || strings.Contains(string(lockBody), fixture.cacheRoot) {
		t.Fatal("selection lock contains machine-local paths")
	}
	var lock runbundle.SelectionLock
	if err := json.Unmarshal(lockBody, &lock); err != nil {
		t.Fatal(err)
	}
	if err := runbundle.ValidateSelectionLock(lock); err != nil {
		t.Fatalf("persisted selection lock is invalid: %v", err)
	}
}

func TestMaterializeZIPPackReadsMetadataWithoutExecutingEntries(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	manifest, err := os.ReadFile(fixture.packPath)
	if err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(filepath.Dir(fixture.packPath), "selection.zip")
	archive, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(archive)
	entry, err := writer.Create("benchmark_selection/selection.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(manifest); err != nil {
		t.Fatal(err)
	}
	script, err := writer.Create("benchmark_selection/materialize.py")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := script.Write([]byte("open(" + strconv.Quote(fixture.markerPath) + ", 'w').write('bad')\n")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	// When
	result, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + zipPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Suites) != 2 || len(result.Lock.Cases) != 2 {
		t.Fatalf("ZIP selection metadata was not materialized: %#v", result)
	}
	if _, err := os.Stat(fixture.markerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ZIP script entry was executed: %v", err)
	}
}

func TestMaterializeReusesVerifiedCache(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	input := MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot}
	first, err := Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}

	// When
	second, err := Materialize(context.Background(), input)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if !second.CacheHit || second.Root != first.Root || second.Lock.SelectedContentSHA256 != first.Lock.SelectedContentSHA256 {
		t.Fatal("verified selection cache was not reused")
	}
}

func TestMaterializeConcurrentRequestsPublishOneVerifiedGeneration(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	input := MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := make(chan struct{})
	type outcome struct {
		result MaterializedSelection
		err    error
	}
	outcomes := make(chan outcome, 2)
	for range 2 {
		go func() {
			<-start
			result, err := Materialize(ctx, input)
			outcomes <- outcome{result: result, err: err}
		}()
	}

	// When
	close(start)
	results := make([]outcome, 0, 2)
	for range 2 {
		select {
		case result := <-outcomes:
			results = append(results, result)
		case <-ctx.Done():
			t.Fatal("concurrent materialization did not finish")
		}
	}
	first, second := results[0], results[1]

	// Then
	if first.err != nil || second.err != nil {
		t.Fatalf("concurrent materialization failed: %v / %v", first.err, second.err)
	}
	if first.result.Root != second.result.Root || first.result.Lock.SelectedContentSHA256 != second.result.Lock.SelectedContentSHA256 {
		t.Fatal("concurrent materialization published divergent generations")
	}
	if first.result.CacheHit == second.result.CacheHit {
		t.Fatalf("expected one publisher and one verified reuse: cache_hit=%v/%v", first.result.CacheHit, second.result.CacheHit)
	}
}

func TestMaterializeRejectsStaleCache(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	input := MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot}
	result, err := Materialize(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	writeSelectionFixtureFile(t, filepath.Join(materializedSuitePath(t, result.Suites, "suite-one"), "cases", "keep", "prompt.md"), "stale\n", 0o644)

	// When
	_, err = Materialize(context.Background(), input)

	// Then
	var materializationError *MaterializationError
	if !errors.As(err, &materializationError) || materializationError.Code != ErrStaleCache {
		t.Fatalf("stale cache was accepted: %v", err)
	}
}

func TestMaterializeRejectsInvalidPinnedSourceBeforePublishing(t *testing.T) {
	tests := []struct {
		name    string
		options pinnedFixtureOptions
		code    MaterializationErrorCode
	}{
		{name: "evidence hash mismatch", options: pinnedFixtureOptions{evidenceHash: strings.Repeat("f", 40)}, code: ErrEvidenceHashMismatch},
		{name: "missing selected case", options: pinnedFixtureOptions{missingCase: true}, code: ErrMissingCase},
		{name: "source symlink", options: pinnedFixtureOptions{withSymlink: true}, code: ErrUnsafeSourceTree},
		{name: "commit mismatch", options: pinnedFixtureOptions{commit: strings.Repeat("f", 40)}, code: ErrRepositoryMismatch},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Given
			fixture := createPinnedSelectionFixture(t, test.options)

			// When
			_, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})

			// Then
			var materializationError *MaterializationError
			if !errors.As(err, &materializationError) || materializationError.Code != test.code {
				t.Fatalf("wrong materialization error: %v", err)
			}
			if entries, readErr := os.ReadDir(fixture.cacheRoot); readErr == nil && len(entries) != 0 {
				t.Fatalf("failed materialization published cache entries: %#v", entries)
			}
		})
	}
}

func TestMaterializeHonorsCancellationBeforeFilesystemWrites(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// When
	_, err := Materialize(ctx, MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})

	// Then
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation was ignored: %v", err)
	}
	if _, statErr := os.Stat(fixture.cacheRoot); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cancelled materialization wrote cache: %v", statErr)
	}
}

func TestNormalizeSourceCanonicalizesOnlySelectionPath(t *testing.T) {
	// Given
	manifest := filepath.Join(t.TempDir(), "selection.json")
	raw := "selection::" + filepath.Join(filepath.Dir(manifest), ".", "selection.json") + "#small"

	// When
	normalized, err := NormalizeSource(raw)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if normalized != "selection::"+manifest+"#small" || !IsSelectionSource(normalized) {
		t.Fatalf("selection source was not normalized: %q", normalized)
	}
}

func materializedSuitePath(t *testing.T, suites []MaterializedSuite, name string) string {
	t.Helper()
	for _, suite := range suites {
		if suite.Name == name {
			return suite.Path
		}
	}
	t.Fatalf("missing materialized suite %q", name)
	return ""
}

func assertSelectionFileBytes(t *testing.T, path, expected string) {
	t.Helper()
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != expected {
		t.Fatalf("%s bytes = %q, want %q", path, actual, expected)
	}
}
