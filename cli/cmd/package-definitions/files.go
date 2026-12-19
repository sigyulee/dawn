package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"dawn.local/dawn/runner/runner-core/testassets"
)

// Only these reviewed definition files belong in the CLI. Keep tests and
// workstation files out of the payload even if present in the source tree.
var runtimeFiles = []string{
	"claude-code/definition.toml",
	"claude-code/hooks/install-check.js",
	"claude-code/hooks/install-run.js",
	"claude-code/hooks/run-prepare.js",
	"claude-code/hooks/snapshot-prepare.js",
	"claude-code/hooks/trajectory-collect.js",
	"claude-code/hooks/translate-unified.js",
	"claude-code/schema.json",
	"codex/definition.toml",
	"codex/hooks/clean-app-server.js",
	"codex/hooks/clean-config.js",
	"codex/hooks/clean-instructions.js",
	"codex/hooks/clean-profile.js",
	"codex/hooks/codex-version.js",
	"codex/hooks/install-check.js",
	"codex/hooks/install-run.js",
	"codex/hooks/run-prepare.js",
	"codex/hooks/snapshot-prepare.js",
	"codex/hooks/trajectory-collect.js",
	"codex/hooks/translate-unified.js",
	"codex/schema.json",
	"gemini-cli/definition.toml",
	"gemini-cli/hooks/install-check.js",
	"gemini-cli/hooks/install-run.js",
	"gemini-cli/hooks/lib/settings.js",
	"gemini-cli/hooks/lib/stream_json_to_atif.js",
	"gemini-cli/hooks/run-prepare.js",
	"gemini-cli/hooks/trajectory-collect.js",
	"gemini-cli/hooks/translate-unified.js",
	"gemini-cli/schema.json",
	"opencode/definition.toml",
	"opencode/hooks/install-check.js",
	"opencode/hooks/install-run.js",
	"opencode/hooks/run-prepare.js",
	"opencode/hooks/trajectory-collect.js",
	"opencode/hooks/translate-unified.js",
	"opencode/hooks/validate-config.js",
	"opencode/schema.json",
	"pi/definition.toml",
	"pi/hooks/install-check.js",
	"pi/hooks/install-run.js",
	"pi/hooks/lib/pi_json_to_atif.js",
	"pi/hooks/run-prepare.js",
	"pi/hooks/trajectory-collect.js",
	"pi/hooks/translate-unified.js",
	"pi/schema.json",
}

func packDefinitions(source string, paths []string) (testassets.Descriptor, error) {
	var empty testassets.Descriptor
	pending := make(map[string]bool, len(paths))
	for _, name := range paths {
		pending[name] = true
	}
	stage, err := os.MkdirTemp("", "dawn-definitions-*")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(stage)
	err = filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(rel)
		if !pending[key] {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("expected regular file %q", key)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		dest := filepath.Join(stage, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		mode := fs.FileMode(0644)
		if filepath.Ext(rel) == ".js" {
			mode = 0755
		}
		if err := os.WriteFile(dest, data, mode); err != nil {
			return err
		}
		delete(pending, key)
		return nil
	})
	if err != nil {
		return empty, err
	}
	for _, name := range paths {
		if pending[name] {
			return empty, fmt.Errorf("missing definition file %q", name)
		}
	}
	return testassets.PackDir(stage)
}
