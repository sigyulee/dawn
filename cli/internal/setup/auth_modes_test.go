package setup

import (
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
)

func TestSetupAuthenticationModesPreserveNativeCredentialVariables(t *testing.T) {
	keys := []string{"OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN"}
	for _, key := range keys {
		t.Setenv(key, "ambient-"+key)
	}
	file := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(file, []byte(`{"tokens":{"access_token":"fixture-file"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode         wizard.AuthMode
		backend, key string
	}{{wizard.AuthFile, "auth_json", ""}, {wizard.CodexKey, "codex_api_key", "CODEX_API_KEY"}, {wizard.OpenAIKey, "openai_api_key", "OPENAI_API_KEY"}, {wizard.CodexToken, "codex_access_token", "CODEX_ACCESS_TOKEN"}} {
		t.Run(string(tc.mode), func(t *testing.T) {
			value := "selected-fixture"
			if tc.mode == wizard.AuthFile {
				value = file
			}
			auth, err := resolveAuth(wizard.Basics{AuthMode: tc.mode, AuthValue: value})
			if err != nil {
				t.Fatal(err)
			}
			if auth.mode != tc.backend {
				t.Fatal("backend auth mode changed meaning")
			}
			for _, key := range keys {
				want := ""
				if key == tc.key {
					want = "selected-fixture"
				}
				if auth.env[key] != want {
					t.Fatalf("wrong credential in %s", key)
				}
			}
		})
	}
}

func TestSetupCodexAPIKeyFallsBackOnlyToCodexAPIKey(t *testing.T) {
	t.Setenv("CODEX_API_KEY", "fixture-native-codex")
	t.Setenv("OPENAI_API_KEY", "conflicting-openai")
	t.Setenv("CODEX_ACCESS_TOKEN", "conflicting-pat")
	auth, err := resolveAuth(wizard.Basics{AuthMode: wizard.CodexKey})
	if err != nil || auth.env["CODEX_API_KEY"] != "fixture-native-codex" || auth.env["OPENAI_API_KEY"] != "" || auth.env["CODEX_ACCESS_TOKEN"] != "" {
		t.Fatalf("wrong environment fallback: %v", err)
	}
}

func TestSavedCodexAPIKeyAndAccessTokenModesKeepTheirMeaning(t *testing.T) {
	for _, mode := range []wizard.AuthMode{wizard.CodexKey, wizard.CodexToken} {
		session, err := New(Config{Home: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		draft := session.Defaults()
		draft.AuthMode = mode
		draft.AuthValue = "private-fixture"
		if err := session.SaveDefaults(draft); err != nil {
			t.Fatal(err)
		}
		reloaded, err := New(session.config)
		if err != nil {
			t.Fatal(err)
		}
		got := reloaded.Defaults()
		if got.AuthMode != mode || got.AuthValue != "" {
			t.Fatal("saved mode changed meaning or persisted credential")
		}
	}
}
