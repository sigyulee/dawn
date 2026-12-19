package runhistory

import (
	"regexp"
	"strings"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"github.com/pelletier/go-toml/v2"
)

const maxEmbeddedConfigBytes = 1 << 20

var exactCodexVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)

func requestedConfiguration(agent runbundle.Agent) RequestedConfiguration {
	requested := RequestedConfiguration{
		AgentDefinition:  strings.TrimSpace(agent.Definition.Manifest.Name),
		AgentConfig:      strings.TrimSpace(agent.Config.Name),
		ExecutionProfile: "ordinary",
	}
	if raw, ok := agent.Config.Input["execution_profile"].(string); ok && strings.TrimSpace(raw) != "" {
		requested.ExecutionProfile = strings.TrimSpace(raw)
	}
	if raw, ok := agent.Config.Input["codex_version"].(string); ok {
		requested.CLIVersion = strings.TrimSpace(raw)
	}
	if agent.Config.Unified != nil {
		requested.Model = strings.TrimSpace(agent.Config.Unified.Model)
		requested.Effort = strings.TrimSpace(agent.Config.Unified.ReasoningLevel)
		return requested
	} else {
		if raw, ok := agent.Config.Input["model"].(string); ok {
			requested.Model = strings.TrimSpace(raw)
		}
		if raw, ok := agent.Config.Input["model_reasoning_effort"].(string); ok {
			requested.Effort = strings.TrimSpace(raw)
		}
		if raw, ok := agent.Config.Input["reasoning_level"].(string); ok && requested.Effort == "" {
			requested.Effort = strings.TrimSpace(raw)
		}
	}
	rawConfig, ok := agent.Config.Input["config_toml"].(string)
	if !ok || len(rawConfig) > maxEmbeddedConfigBytes {
		return requested
	}
	var config struct {
		Model  string `toml:"model"`
		Effort string `toml:"model_reasoning_effort"`
	}
	if err := toml.Unmarshal([]byte(rawConfig), &config); err != nil {
		return requested
	}
	if value := strings.TrimSpace(config.Model); value != "" {
		requested.Model = value
	}
	if value := strings.TrimSpace(config.Effort); value != "" {
		requested.Effort = value
	}
	return requested
}

func exactNumericVersion(value string) bool {
	return exactCodexVersionPattern.MatchString(strings.TrimSpace(value))
}
