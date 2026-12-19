package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/platform"
)

func TestSavedDefaultsNeverPersistToken(t *testing.T) {
	// Given
	home := t.TempDir()
	session, err := New(Config{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	draft := session.Defaults()
	draft.AuthMode = wizard.CodexToken
	draft.AuthValue = "secret-token"
	draft.Model = "custom-model"
	draft.RetryCount = 0
	draft.TargetPlatform = platform.Target(platform.PlatformLinuxARM64)
	draft.ExecutionProfile = "clean"
	draft.CodexVersion = "0.154.0"
	draft.AgentDeadlineSeconds = 45
	draft.ObservedInputTokens = 1000
	draft.ObservedOutputTokens = 200
	draft.ObservedTotalTokens = 1100
	// When
	if err := session.SaveDefaults(draft); err != nil {
		t.Fatal(err)
	}
	// Then
	body, err := os.ReadFile(filepath.Join(home, "recent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "secret-token") || strings.Contains(string(body), "AuthValue") {
		t.Fatal("credential persisted")
	}
	info, err := os.Stat(filepath.Join(home, "recent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("defaults permissions: %o", info.Mode().Perm())
	}
	reloaded, err := New(Config{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Defaults()
	if got.AuthValue != "" || got.Model != "custom-model" || got.RetryCount != 0 || got.TargetPlatform != draft.TargetPlatform || got.ExecutionProfile != "clean" || got.CodexVersion != "0.154.0" || got.AgentDeadlineSeconds != 45 || got.ObservedInputTokens != 1000 || got.ObservedOutputTokens != 200 || got.ObservedTotalTokens != 1100 {
		t.Fatal("saved preferences did not round trip safely")
	}
}

func TestAuthFileDefaultPersistsOnlyItsPath(t *testing.T) {
	// Given
	session, err := New(Config{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	draft := session.Defaults()
	draft.AuthMode = wizard.AuthFile
	draft.AuthValue = "/selected/auth.json"
	// When
	if err := session.SaveDefaults(draft); err != nil {
		t.Fatal(err)
	}
	// Then
	reloaded, err := New(session.config)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Defaults().AuthValue != "/selected/auth.json" {
		t.Fatal("selected auth file path was lost")
	}
}
