package agentserverembed

import (
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/runner/runner-core/testassets"
)

func TestDefinitionsUseSelectedCacheAndReuseExactVersion(t *testing.T) {
	source, cache := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "codex", "definition.toml"), []byte("name = 'codex'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	assets, err := testassets.PackDir(source)
	if err != nil {
		t.Fatal(err)
	}
	root, err := materializeDefinitions(cache, assets)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "codex", "definition.toml"))
	if err != nil || string(got) != "name = 'codex'\n" {
		t.Fatalf("definition missing: %q %v", got, err)
	}
	second, err := materializeDefinitions(cache, assets)
	if err != nil || second != root {
		t.Fatalf("cache not reused: %s %v", second, err)
	}
}
