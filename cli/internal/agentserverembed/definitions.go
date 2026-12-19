package agentserverembed

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"dawn.local/dawn/runner/runner-core/testassets"
)

// Definitions returns the versioned built-in agent definitions in the selected cache.
func Definitions(cacheRoot string) (string, error) {
	body, err := embeddedFiles.ReadFile("generated/definitions.json")
	if err != nil {
		return "", fmt.Errorf("built-in definitions are missing; run scripts/prepare-embedded-agent-server.sh before building: %w", err)
	}
	var assets testassets.Descriptor
	if err := json.Unmarshal(body, &assets); err != nil {
		return "", fmt.Errorf("decode built-in definitions: %w", err)
	}
	return materializeDefinitions(cacheRoot, assets)
}

func materializeDefinitions(cacheRoot string, assets testassets.Descriptor) (string, error) {
	if err := testassets.ValidateDescriptor(assets, testassets.DefaultMaxArchiveBytes); err != nil {
		return "", err
	}
	parent := filepath.Join(cacheRoot, "definitions")
	target := filepath.Join(parent, assets.ArchiveTGZSHA256)
	if _, err := os.Stat(filepath.Join(target, "codex", "definition.toml")); err == nil {
		return target, nil
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(parent, ".extract-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := testassets.Materialize(assets, stage, testassets.DefaultMaxArchiveBytes); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		if _, existing := os.Stat(filepath.Join(target, "codex", "definition.toml")); existing == nil {
			return target, nil
		}
		return "", fmt.Errorf("publish built-in definitions cache: %w", err)
	}
	return target, nil
}

func NewProviderWithCacheRoot(cacheRoot string) (*Provider, error) {
	return newProvider(cacheRoot, embeddedFiles)
}
