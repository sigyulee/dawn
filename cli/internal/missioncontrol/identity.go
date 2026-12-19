package missioncontrol

import (
	"strings"
	"unicode"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"github.com/charmbracelet/x/ansi"
	"github.com/pelletier/go-toml/v2"
)

func displayText(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(value))
}

func configuredAgentLabel(agent runbundle.Agent) string {
	model, effort := "", ""
	if agent.Config.Unified != nil {
		model, effort = agent.Config.Unified.Model, agent.Config.Unified.ReasoningLevel
	} else if raw, ok := agent.Config.Input["config_toml"].(string); ok {
		var config struct {
			Model  string `toml:"model"`
			Effort string `toml:"model_reasoning_effort"`
		}
		if toml.Unmarshal([]byte(raw), &config) == nil {
			model, effort = config.Model, config.Effort
		}
	} else {
		model, _ = agent.Config.Input["model"].(string)
	}
	parts := make([]string, 0, 3)
	for _, v := range []string{agent.Definition.Manifest.Name, model, effort} {
		if strings.TrimSpace(v) != "" {
			parts = append(parts, displayText(v))
		}
	}
	return strings.Join(parts, " · ")
}
