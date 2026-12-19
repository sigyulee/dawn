package localexecutor

import (
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/runner/runner-core/agentdef"
)

func TestSelectedAuthJSONWinsOverAmbientAPIKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "ambient-api")
	t.Setenv("CODEX_ACCESS_TOKEN", "ambient-pat")
	file := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(file, []byte(`{"tokens":{"access_token":"selected-auth"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	env, err := SelectAuthEnvironment("auth_json", nil)
	if err != nil {
		t.Fatal(err)
	}
	injectRequiredAgentEnv(env, []string{"OPENAI_API_KEY"})
	files, err := resolveLocalAuthCredentials(env, []string{"OPENAI_API_KEY"}, []agentdef.AuthLocalCredential{codexLocalCredential()}, file)
	if err != nil || len(files) != 1 || env["OPENAI_API_KEY"] != "" || env["CODEX_ACCESS_TOKEN"] != "" {
		t.Fatalf("selection: %v, files=%d, err=%v", env, len(files), err)
	}
}

func TestSelectedAccessTokenNeverBecomesAPIKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "ambient-api")
	t.Setenv("CODEX_ACCESS_TOKEN", "ambient-pat")
	env, err := SelectAuthEnvironment("codex_access_token", map[string]string{"CODEX_ACCESS_TOKEN": "selected-pat"})
	if err != nil {
		t.Fatal(err)
	}
	injectRequiredAgentEnv(env, []string{"OPENAI_API_KEY"})
	files, err := resolveLocalAuthCredentials(env, []string{"OPENAI_API_KEY"}, []agentdef.AuthLocalCredential{codexLocalCredential()}, "/missing/auth.json")
	if err != nil || len(files) != 0 || env["OPENAI_API_KEY"] != "" || env["CODEX_ACCESS_TOKEN"] != "selected-pat" {
		t.Fatalf("selection failed: files=%d, err=%v", len(files), err)
	}
}

func TestExplicitMissingTokenDoesNotFallback(t *testing.T) {
	t.Setenv("CODEX_ACCESS_TOKEN", "")
	t.Setenv("OPENAI_API_KEY", "ambient-api")
	if _, err := SelectAuthEnvironment("codex_access_token", nil); err == nil {
		t.Fatal("missing PAT silently accepted")
	}
}

func TestLegacyAuthStillUsesFileWhenOnlyAmbientPATExists(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("CODEX_ACCESS_TOKEN", "ambient-pat")
	file := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(file, []byte(`{"tokens":{"access_token":"legacy-file"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	env, err := SelectAuthEnvironment("", nil)
	if err != nil {
		t.Fatal(err)
	}
	files, err := resolveLocalAuthCredentials(env, []string{"OPENAI_API_KEY"}, []agentdef.AuthLocalCredential{codexLocalCredential()}, file)
	if err != nil || len(files) != 1 {
		t.Fatalf("legacy selection changed: files=%d, err=%v", len(files), err)
	}
}
