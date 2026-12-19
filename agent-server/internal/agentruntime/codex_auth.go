package agentruntime

import (
	"os"

	"dawn.local/dawn/agent-server/internal/state"
)

func codexRequiredEnv(agent state.AgentRecord) ([]string, bool) {
	if agent.Definition == nil || agent.Definition.Snapshot.Manifest.Name != "codex" {
		return nil, false
	}
	mode := os.Getenv("DAWN_AUTH_MODE")
	if mode == "" && agent.Config != nil {
		mode, _ = agent.Config.Snapshot.Input["auth_mode"].(string)
	}
	switch mode {
	case "codex_api_key":
		return []string{"CODEX_API_KEY"}, true
	case "codex_access_token":
		return []string{"CODEX_ACCESS_TOKEN"}, true
	case "auth_json", "openai_api_key":
		return []string{"OPENAI_API_KEY"}, true
	}
	return nil, false
}
