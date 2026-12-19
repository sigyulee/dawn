package main

import (
	"dawn.local/dawn/runner/runner-core/testassets"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyRuntimeFilesAreEmbedded(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"definition.toml", "notes.log", "extra.js"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("example"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	packed, err := packDefinitions(root, []string{"definition.toml"})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"definition.toml": true, "notes.log": false, "extra.js": false} {
		got, err := testassets.ContainsPath(packed, name, testassets.DefaultMaxArchiveBytes)
		if err != nil || got != want {
			t.Fatalf("file %q present=%v, want %v, err=%v", name, got, want, err)
		}
	}
}
func TestRejectIncompleteDefinitions(t *testing.T) {
	root := t.TempDir()
	paths := []string{"definition.toml"}
	if _, err := packDefinitions(root, paths); err == nil {
		t.Fatal("missing definition accepted")
	}
	if err := os.Symlink("other.toml", filepath.Join(root, paths[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := packDefinitions(root, paths); err == nil {
		t.Fatal("linked definition accepted")
	}
}
