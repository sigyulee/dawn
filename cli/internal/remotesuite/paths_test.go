package remotesuite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveUsesSelectedCacheRoot(t *testing.T) {
	root := t.TempDir()
	r := New()
	r.git = &fakeGitRunner{queue: []fakeGitFetch{{commit: strings.Repeat("a", 40), files: minimalSuiteFiles("selected")}}}
	r.homeDir = func() (string, error) { t.Fatal("explicit cache must not depend on home"); return "", nil }
	result, err := r.Resolve(context.Background(), ResolveInput{Suite: "https://github.com/example/suites", CacheRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, result.LocalPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("cache escaped selected root: %s", result.LocalPath)
	}
}

func TestResolveUsesLiteralWhitespaceCacheRoot(t *testing.T) {
	// Given
	cacheRoot := filepath.Join(t.TempDir(), "cache \t\n")
	resolver := New()
	resolver.git = &fakeGitRunner{queue: []fakeGitFetch{{commit: strings.Repeat("a", 40), files: minimalSuiteFiles("selected")}}}

	// When
	result, err := resolver.Resolve(context.Background(), ResolveInput{Suite: "https://github.com/example/suites", CacheRoot: cacheRoot})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(cacheRoot, result.LocalPath)
	if err != nil || strings.HasPrefix(relative, "..") {
		t.Fatalf("literal cache root changed: %s", result.LocalPath)
	}
	if _, err := os.Stat(strings.TrimSpace(cacheRoot)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("trimmed cache root was selected: %v", err)
	}
}

func TestGitHubTreeLinkKeepsBranchAndSuite(t *testing.T) {
	spec, err := parseSuite("https://github.com/acme/evals/tree/release-1/suites/terminal")
	if err != nil {
		t.Fatal(err)
	}
	if spec.RepoURL != "https://github.com/acme/evals" || spec.Ref != "release-1" || spec.Subdir != "suites/terminal" {
		t.Fatalf("wrong suite link: %#v", spec)
	}
}

func TestRemoteLinkRejectsEmbeddedCredentials(t *testing.T) {
	_, err := parseSuite("https://secret:token@github.com/acme/evals")
	if err == nil {
		t.Fatal("credential-bearing suite link accepted")
	}
}
