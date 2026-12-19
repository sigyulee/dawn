package selections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMaterializePostParseErrorRetainsPackPathContext(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{missingCase: true})
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(workingDirectory, fixture.packPath)
	if err != nil {
		t.Fatal(err)
	}
	rawSource := "selection::" + relative + "#small"

	// When
	_, err = Materialize(context.Background(), MaterializeInput{Source: rawSource, CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})

	// Then
	var materializationError *MaterializationError
	if !errors.As(err, &materializationError) {
		t.Fatalf("post-parse failure is not a MaterializationError: %v", err)
	}
	if materializationError.RawPath != relative || materializationError.ResolvedPath != fixture.packPath {
		t.Fatalf("pack path context lost: raw=%q resolved=%q", materializationError.RawPath, materializationError.ResolvedPath)
	}
	pathContext, err := ResolveSourcePath(rawSource)
	if err != nil {
		t.Fatal(err)
	}
	if pathContext.RawPath != relative || pathContext.ResolvedPath != fixture.packPath {
		t.Fatalf("public path context mismatch: %#v", pathContext)
	}
}
