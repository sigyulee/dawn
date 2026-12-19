package selections

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaterializePreservesLiteralWhitespaceInFilesystemPaths(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	packPath := fixture.packPath + " \t\n"
	if err := os.Rename(fixture.packPath, packPath); err != nil {
		t.Fatal(err)
	}
	repositoryRoot := fixture.repositoryRoot + " \t\n"
	if err := os.Rename(fixture.repositoryRoot, repositoryRoot); err != nil {
		t.Fatal(err)
	}
	cacheRoot := fixture.cacheRoot + " \t\n"
	rawSource := "selection::" + packPath + "#small"

	// When
	materialized, err := Materialize(context.Background(), MaterializeInput{Source: rawSource, CacheRoot: cacheRoot, RepositoryRoot: repositoryRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(materialized.Root, cacheRoot+string(os.PathSeparator)) {
		t.Fatalf("literal cache path was rewritten: %q", materialized.Root)
	}
	if _, err := os.Stat(strings.TrimSpace(cacheRoot)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("trimmed cache target was selected: %v", err)
	}
	pathContext, err := ResolveSourcePath(rawSource)
	if err != nil {
		t.Fatal(err)
	}
	if pathContext.RawPath != packPath || pathContext.ResolvedPath != filepath.Clean(packPath) {
		t.Fatalf("literal pack path changed: %#v", pathContext)
	}
}
