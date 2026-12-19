package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
)

func TestSelectedCredentialOverridesAmbientMode(t *testing.T) {
	// Given
	t.Setenv("OPENAI_API_KEY", "ambient-key")
	t.Setenv("CODEX_ACCESS_TOKEN", "ambient-token")
	// When
	auth, err := resolveAuth(wizard.Basics{AuthMode: wizard.CodexToken, AuthValue: "selected-token"})
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if auth.mode != "codex_access_token" || auth.env["CODEX_ACCESS_TOKEN"] != "selected-token" || auth.env["OPENAI_API_KEY"] != "" {
		t.Fatal("explicit selection did not isolate the chosen credential")
	}
}

func TestSelectedEnvironmentFallbackNeverSwitchesProviders(t *testing.T) {
	// Given
	t.Setenv("OPENAI_API_KEY", "ambient-key")
	t.Setenv("CODEX_ACCESS_TOKEN", "")
	// When
	_, err := resolveAuth(wizard.Basics{AuthMode: wizard.CodexToken})
	// Then
	if err == nil || strings.Contains(err.Error(), "ambient-key") {
		t.Fatal("missing selected credential accepted or leaked")
	}
}

func TestInvalidAuthJSONDoesNotLeakPayload(t *testing.T) {
	// Given
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(path, []byte(`{"tokens":{"access_token":"secret-value"`), 0600); err != nil {
		t.Fatal(err)
	}
	// When
	_, err := resolveAuth(wizard.Basics{AuthMode: wizard.AuthFile, AuthValue: path})
	// Then
	if err == nil || strings.Contains(err.Error(), "secret-value") {
		t.Fatal("invalid JSON accepted or payload leaked")
	}
}
