package remotesuite

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeObjectRepositoryRunner struct {
	fetches int
}

func (f *fakeObjectRepositoryRunner) CheckAvailable(context.Context) error { return nil }

func (f *fakeObjectRepositoryRunner) FetchObjects(_ context.Context, request objectRepositoryRequest) (string, error) {
	f.fetches++
	if err := os.MkdirAll(request.gitDir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(request.gitDir, "valid"), []byte(request.revision), 0o644); err != nil {
		return "", err
	}
	return request.revision, nil
}

func (f *fakeObjectRepositoryRunner) ValidateObjects(_ context.Context, request objectRepositoryRequest) error {
	body, err := os.ReadFile(filepath.Join(request.gitDir, "valid"))
	if err != nil {
		return err
	}
	if string(body) != request.revision {
		return fmt.Errorf("wrong revision")
	}
	return nil
}

func TestResolvePinnedRepositoryCachesOneVerifiedObjectDatabase(t *testing.T) {
	// Given
	cacheRoot := t.TempDir()
	objects := &fakeObjectRepositoryRunner{}
	resolver := &Resolver{homeDir: os.UserHomeDir, git: &fakeGitRunner{}, objects: objects, now: func() time.Time { return time.Unix(1, 0).UTC() }, lockTimeout: time.Second, lockPoll: time.Millisecond}
	revision := strings.Repeat("a", 40)
	input := PinnedRepositoryInput{Suite: "https://github.com/example/suites/tree/" + revision + "/suite-one", CacheRoot: cacheRoot}

	// When
	first, err := resolver.ResolvePinnedRepository(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := resolver.ResolvePinnedRepository(context.Background(), input)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if !first.Fetched || second.Fetched || first.GitDir != second.GitDir || objects.fetches != 1 {
		t.Fatalf("pinned object cache was not reused: first=%#v second=%#v fetches=%d", first, second, objects.fetches)
	}
}

func TestResolvePinnedRepositoryRefetchesInvalidObjectDatabase(t *testing.T) {
	// Given
	cacheRoot := t.TempDir()
	objects := &fakeObjectRepositoryRunner{}
	resolver := &Resolver{homeDir: os.UserHomeDir, git: &fakeGitRunner{}, objects: objects, now: func() time.Time { return time.Unix(1, 0).UTC() }, lockTimeout: time.Second, lockPoll: time.Millisecond}
	revision := strings.Repeat("b", 40)
	input := PinnedRepositoryInput{Suite: "https://github.com/example/suites/tree/" + revision + "/suite-one", CacheRoot: cacheRoot}
	first, err := resolver.ResolvePinnedRepository(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(first.GitDir, "valid")); err != nil {
		t.Fatal(err)
	}

	// When
	second, err := resolver.ResolvePinnedRepository(context.Background(), input)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if !second.Fetched || objects.fetches != 2 {
		t.Fatalf("invalid pinned object cache was trusted: %#v fetches=%d", second, objects.fetches)
	}
}

func TestResolvePinnedRepositoryPreservesLiteralCacheRoot(t *testing.T) {
	// Given
	cacheRoot := filepath.Join(t.TempDir(), "objects \t\n")
	objects := &fakeObjectRepositoryRunner{}
	resolver := &Resolver{homeDir: os.UserHomeDir, git: &fakeGitRunner{}, objects: objects, now: func() time.Time { return time.Unix(1, 0).UTC() }, lockTimeout: time.Second, lockPoll: time.Millisecond}
	revision := strings.Repeat("c", 40)

	// When
	result, err := resolver.ResolvePinnedRepository(context.Background(), PinnedRepositoryInput{Suite: "https://github.com/example/suites/tree/" + revision + "/suite-one", CacheRoot: cacheRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(cacheRoot, result.GitDir)
	if err != nil || strings.HasPrefix(relative, "..") {
		t.Fatalf("literal pinned cache root changed: %s", result.GitDir)
	}
	if _, err := os.Stat(strings.TrimSpace(cacheRoot)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("trimmed pinned cache root was selected: %v", err)
	}
}

func TestShellGitRunnerFetchesPinnedObjectsWithoutCheckingOutCorpus(t *testing.T) {
	// Given
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(filepath.Join(source, "suite-one"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "suite-one", "suite.toml"), []byte("committed bytes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"add", "."},
		{"-c", "user.name=Dawn Test", "-c", "user.email=dawn@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "--quiet", "-m", "fixture"},
	} {
		if err := runGitCommand(ctx, source, "git", args...); err != nil {
			t.Fatal(err)
		}
	}
	revision, err := gitOutput(ctx, source, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	revision = strings.TrimSpace(revision)
	gitDir := filepath.Join(t.TempDir(), "repository.git")
	runner := shellGitRunner{binary: "git"}
	request := objectRepositoryRequest{repoURL: source, revision: revision, gitDir: gitDir}

	// When
	resolved, err := runner.FetchObjects(ctx, request)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if resolved != revision {
		t.Fatalf("resolved commit = %q, want %q", resolved, revision)
	}
	if err := runner.ValidateObjects(ctx, request); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(gitDir, "suite-one", "suite.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("object cache unexpectedly checked out source bytes: %v", err)
	}
	filter, err := gitOutput(ctx, gitDir, "git", "config", "--get", "remote.origin.partialclonefilter")
	if err != nil || strings.TrimSpace(filter) != "blob:none" {
		t.Fatalf("object cache did not retain filtered-fetch policy: %q / %v", filter, err)
	}
	body, err := gitOutput(ctx, gitDir, "git", "show", revision+":suite-one/suite.toml")
	if err != nil || body != "committed bytes\n" {
		t.Fatalf("pinned object missing: %q / %v", body, err)
	}
}
