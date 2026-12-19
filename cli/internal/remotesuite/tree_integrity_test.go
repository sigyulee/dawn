package remotesuite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveRefetchesWhenCachedSuiteBytesNoLongerMatchPinnedTree(t *testing.T) {
	// Given
	cacheRoot := t.TempDir()
	runner := &fakeGitRunner{queue: []fakeGitFetch{
		{commit: strings.Repeat("a", 40), files: minimalSuiteFiles("committed")},
		{commit: strings.Repeat("a", 40), files: minimalSuiteFiles("committed")},
	}}
	resolver := &Resolver{homeDir: os.UserHomeDir, git: runner, now: func() time.Time { return time.Unix(1, 0).UTC() }, lockTimeout: time.Second, lockPoll: time.Millisecond}
	first, err := resolver.Resolve(context.Background(), ResolveInput{Suite: "https://github.com/example/suites", CacheRoot: cacheRoot})
	if err != nil {
		t.Fatal(err)
	}
	if first.SourceTreeSHA256 == "" {
		t.Fatal("fresh cache omitted source-tree proof")
	}
	if err := os.WriteFile(filepath.Join(first.LocalPath, "suite.toml"), []byte("mutated"), 0o644); err != nil {
		t.Fatal(err)
	}

	// When
	second, err := resolver.Resolve(context.Background(), ResolveInput{Suite: "https://github.com/example/suites", CacheRoot: cacheRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if !second.Fetched || len(runner.fetches) != 2 || second.SourceTreeSHA256 != first.SourceTreeSHA256 {
		t.Fatalf("mutated cache was trusted: %#v fetches=%d", second, len(runner.fetches))
	}
}

func TestResolveTreatsLegacyCacheWithoutTreeProofAsMiss(t *testing.T) {
	// Given
	cacheRoot := t.TempDir()
	repositoryURL := "https://github.com/example/suites"
	cacheDir := filepath.Join(cacheRoot, requestKey(repositoryURL, ""))
	if err := os.MkdirAll(filepath.Join(cacheDir, "suite", "cases"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "suite", "suite.toml"), []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "metadata.json"), []byte(`{"schema_version":1,"repo_url":"https://github.com/example/suites","resolved_commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &fakeGitRunner{queue: []fakeGitFetch{{commit: strings.Repeat("a", 40), files: minimalSuiteFiles("verified")}}}
	resolver := &Resolver{homeDir: os.UserHomeDir, git: runner, now: func() time.Time { return time.Unix(1, 0).UTC() }, lockTimeout: time.Second, lockPoll: time.Millisecond}

	// When
	result, err := resolver.Resolve(context.Background(), ResolveInput{Suite: repositoryURL, CacheRoot: cacheRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if !result.Fetched || result.SourceTreeSHA256 == "" || len(runner.fetches) != 1 {
		t.Fatalf("legacy unverified cache was reused: %#v", result)
	}
}
