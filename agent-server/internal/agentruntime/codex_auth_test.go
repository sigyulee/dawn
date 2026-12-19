package agentruntime

import (
	"reflect"
	"testing"

	"dawn.local/dawn/agent-server/internal/state"
	"dawn.local/dawn/runner/runner-core/agentdef"
)

func TestCodexRequiredEnvKeepsAccessTokenDistinct(t *testing.T) {
	t.Setenv("DAWN_AUTH_MODE", "codex_access_token")
	t.Setenv("OPENAI_API_KEY", "ambient-key")
	agent := state.AgentRecord{Definition: &state.DefinitionRecord{Snapshot: agentdef.DefinitionSnapshot{Manifest: agentdef.Manifest{Name: "codex", Auth: agentdef.AuthSpec{RequiredEnv: []string{"OPENAI_API_KEY"}}}}}}
	var runtime Runtime
	if got := runtime.RequiredEnv(agent); !reflect.DeepEqual(got, []string{"CODEX_ACCESS_TOKEN"}) {
		t.Fatalf("required env: %v", got)
	}
}

func TestCodexAuthSelectionDoesNotAffectOtherDefinitions(t *testing.T) {
	t.Setenv("DAWN_AUTH_MODE", "codex_access_token")
	agent := state.AgentRecord{Definition: &state.DefinitionRecord{Snapshot: agentdef.DefinitionSnapshot{Manifest: agentdef.Manifest{Name: "other", Auth: agentdef.AuthSpec{RequiredEnv: []string{"OTHER_KEY"}}}}}}
	var runtime Runtime
	if got := runtime.RequiredEnv(agent); !reflect.DeepEqual(got, []string{"OTHER_KEY"}) {
		t.Fatalf("required env: %v", got)
	}
}

func TestCodexRequiredEnvResolvesAllExplicitModes(t *testing.T) {
	for _, tc := range []struct{ mode, key string }{{"auth_json", "OPENAI_API_KEY"}, {"codex_api_key", "CODEX_API_KEY"}, {"openai_api_key", "OPENAI_API_KEY"}, {"codex_access_token", "CODEX_ACCESS_TOKEN"}} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Setenv("DAWN_AUTH_MODE", tc.mode)
			agent := state.AgentRecord{Definition: &state.DefinitionRecord{Snapshot: agentdef.DefinitionSnapshot{Manifest: agentdef.Manifest{Name: "codex"}}}}
			var runtime Runtime
			if got := runtime.RequiredEnv(agent); !reflect.DeepEqual(got, []string{tc.key}) {
				t.Fatalf("wrong required credential for %s: %v", tc.mode, got)
			}
		})
	}
}

func TestCodexAPIKeyDirectConfigUsesNativeRequiredVariable(t *testing.T) {
	t.Setenv("DAWN_AUTH_MODE", "")
	agent := state.AgentRecord{Definition: &state.DefinitionRecord{Snapshot: agentdef.DefinitionSnapshot{Manifest: agentdef.Manifest{Name: "codex"}}}, Config: &state.ConfigRecord{Snapshot: agentdef.ConfigSnapshot{Input: map[string]any{"auth_mode": "codex_api_key"}}}}
	var runtime Runtime
	if got := runtime.RequiredEnv(agent); !reflect.DeepEqual(got, []string{"CODEX_API_KEY"}) {
		t.Fatalf("direct config required env: %v", got)
	}
}
