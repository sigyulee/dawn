package selections

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMaterializeIgnoresGitReplacementObjects(t *testing.T) {
	// Given
	fixture := createPinnedSelectionFixture(t, pinnedFixtureOptions{})
	runSelectionGit(t, fixture.repositoryRoot, "add", "suite-one/cases/keep/prompt.md")
	runSelectionGit(t, fixture.repositoryRoot, "-c", "user.name=Dawn Test", "-c", "user.email=dawn@example.invalid", "commit", "--quiet", "-m", "replacement")
	replacement := stringSelectionGit(t, fixture.repositoryRoot, "rev-parse", "HEAD")
	runSelectionGit(t, fixture.repositoryRoot, "replace", fixture.commit, replacement)

	// When
	materialized, err := Materialize(context.Background(), MaterializeInput{Source: "selection::" + fixture.packPath + "#small", CacheRoot: fixture.cacheRoot, RepositoryRoot: fixture.repositoryRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	assertSelectionFileBytes(t, filepath.Join(materializedSuitePath(t, materialized.Suites, "suite-one"), "cases", "keep", "prompt.md"), "committed prompt\n")
}
