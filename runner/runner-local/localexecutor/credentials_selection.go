package localexecutor

import (
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/agentdef"
)

const authModeEnv = "DAWN_AUTH_MODE"
const codexAccessTokenEnv = "CODEX_ACCESS_TOKEN"
const codexAPIKeyEnv = "CODEX_API_KEY"
const AuthPreviewModeAccessToken AuthPreviewMode = "codex_access_token"

// SelectAuthEnvironment returns transient container environment, never bundle data.
func SelectAuthEnvironment(mode string, explicit map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(explicit)+4)
	for key, value := range explicit {
		out[key] = value
	}
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return out, nil
	}
	selected := ""
	switch mode {
	case "auth_json":
	case "codex_api_key":
		selected = codexAPIKeyEnv
	case "codex_access_token":
		selected = codexAccessTokenEnv
	case "openai_api_key":
		selected = envKeyOpenAIAPIKey
	default:
		return nil, fmt.Errorf("unsupported authentication mode %q", mode)
	}
	out[authModeEnv] = mode
	for _, key := range []string{envKeyOpenAIAPIKey, codexAPIKeyEnv, codexAccessTokenEnv} {
		out[key] = ""
	}
	if selected != "" {
		value, ok := resolveRequiredAgentEnvValue(explicit, selected)
		if !ok {
			return nil, fmt.Errorf("selected authentication requires %s", selected)
		}
		out[selected] = value
	}
	return out, nil
}

func PreviewSelectedAuth(mode string, explicit map[string]string, required []string, credentials []agentdef.AuthLocalCredential, overridePath string) ([]AuthPreview, error) {
	env, err := SelectAuthEnvironment(mode, explicit)
	if err != nil {
		return nil, err
	}
	return PreviewAuth(env, required, credentials, overridePath)
}

func codexAlternativeEnv(env map[string]string, requiredEnv string) string {
	if requiredEnv != envKeyOpenAIAPIKey {
		return ""
	}
	switch env[authModeEnv] {
	case "codex_access_token":
		return codexAccessTokenEnv
	case "codex_api_key":
		return codexAPIKeyEnv
	default:
		return ""
	}
}
