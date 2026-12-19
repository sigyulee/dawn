package localexecutor

import (
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/runner/runner-core/agentdef"
)

func TestAllExplicitAuthModesClearOtherCredentialVariables(t *testing.T) {
	keys := []string{"OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN"}
	for _, key := range keys {
		t.Setenv(key, "ambient-"+key)
	}
	file := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(file, []byte(`{"tokens":{"access_token":"fixture-file"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ mode, key string }{{"auth_json", ""}, {"codex_api_key", "CODEX_API_KEY"}, {"openai_api_key", "OPENAI_API_KEY"}, {"codex_access_token", "CODEX_ACCESS_TOKEN"}} {
		t.Run(tc.mode, func(t *testing.T) {
			explicit := map[string]string{"OPENAI_API_KEY": "conflicting-openai", "CODEX_API_KEY": "conflicting-codex", "CODEX_ACCESS_TOKEN": "conflicting-pat"}
			if tc.key != "" {
				explicit[tc.key] = "selected-value"
			}
			env, err := SelectAuthEnvironment(tc.mode, explicit)
			if err != nil {
				t.Fatal(err)
			}
			injectRequiredAgentEnv(env, []string{"OPENAI_API_KEY"})
			for _, key := range keys {
				want := ""
				if key == tc.key {
					want = "selected-value"
				}
				if env[key] != want {
					t.Fatalf("selected mode did not isolate %s", key)
				}
			}
			path := "/unavailable/auth.json"
			if tc.mode == "auth_json" {
				path = file
			}
			files, err := resolveLocalAuthCredentials(env, []string{"OPENAI_API_KEY"}, []agentdef.AuthLocalCredential{codexLocalCredential()}, path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.key != "" && len(files) != 0 {
				t.Fatal("selected key unnecessarily staged auth.json")
			}
			preview, err := PreviewSelectedAuth(tc.mode, explicit, []string{"OPENAI_API_KEY"}, []agentdef.AuthLocalCredential{codexLocalCredential()}, path)
			if err != nil || len(preview) != 1 {
				t.Fatalf("preview unavailable: %v", err)
			}
			if tc.key != "" && preview[0].RequiredEnv != tc.key {
				t.Fatalf("preview used wrong credential variable: %s", preview[0].RequiredEnv)
			}
		})
	}
}

func TestSelectedCodexAPIKeyOnlyUsesItsOwnEnvironmentFallback(t *testing.T) {
	t.Setenv("CODEX_API_KEY", "")
	t.Setenv("CODEX_ACCESS_TOKEN", "ambient-pat")
	t.Setenv("OPENAI_API_KEY", "ambient-openai")
	if _, err := SelectAuthEnvironment("codex_api_key", nil); err == nil {
		t.Fatal("selected Codex API key fell back to another credential")
	}
	t.Setenv("CODEX_API_KEY", "selected-codex-env")
	env, err := SelectAuthEnvironment("codex_api_key", nil)
	if err != nil || env["CODEX_API_KEY"] != "selected-codex-env" {
		t.Fatalf("selected Codex API env unavailable: %v", err)
	}
}
