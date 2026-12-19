package selections

import (
	"context"
	"fmt"
	"strings"

	"dawn.local/dawn/cli/internal/remotesuite"
)

func resolveSourceSuites(ctx context.Context, input MaterializeInput, selection Selection) (map[string]sourceSuite, func(), error) {
	if strings.TrimSpace(input.RepositoryRoot) != "" {
		return exportPinnedRepository(ctx, input.RepositoryRoot, selection)
	}
	sourceURL := repositoryURL(selection.Manifest.Source.Repository)
	revision := strings.ToLower(selection.Manifest.Source.Commit)
	suites := selectedSuiteNames(selection)
	if len(suites) == 0 {
		return nil, nil, &MaterializationError{Code: ErrMissingSuite, Detail: "selection contains no suites"}
	}
	resolved, err := remotesuite.ResolvePinnedRepository(ctx, remotesuite.PinnedRepositoryInput{Suite: exactSuiteSource(sourceURL, revision, suites[0]), CacheRoot: input.CacheRoot})
	if err != nil {
		return nil, nil, &MaterializationError{Code: ErrRepositoryMismatch, Path: sourceURL, Detail: "resolve exact pinned repository objects", Err: err}
	}
	if resolved.RepoURL != sourceURL || resolved.ResolvedCommit != revision {
		return nil, nil, &MaterializationError{Code: ErrRepositoryMismatch, Path: sourceURL, Detail: "resolved repository does not match declared revision"}
	}
	return exportPinnedRepository(ctx, resolved.GitDir, selection)
}

func repositoryURL(repository string) string {
	return "https://github.com/" + repository
}

func exactSuiteSource(sourceURL, revision, suite string) string {
	return fmt.Sprintf("%s/tree/%s/%s", sourceURL, revision, suite)
}
