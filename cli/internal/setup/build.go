package setup

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
	"github.com/pelletier/go-toml/v2"
)

func (s *Session) Build(ctx context.Context, result wizard.Result) (run PreparedRun, err error) {
	if err := ctx.Err(); err != nil {
		return run, err
	}
	rawBasics := result.Basics
	basics, err := s.normalizeBasics(result.Basics)
	if err != nil {
		return run, err
	}
	s.mu.Lock()
	prepared, ok := s.prepared[result.Prepared.ID]
	if ok {
		prepared.suites = cloneSuites(prepared.suites)
	}
	s.mu.Unlock()
	if !ok {
		return run, fmt.Errorf("the selected preparation is unavailable; prepare the setup again")
	}
	if wizard.PreparationKey(basics) != prepared.key {
		return run, fmt.Errorf("setup changed after preparation; prepare the new selection before starting")
	}
	draft := result.Draft
	if err := validateRuntime(draft, len(prepared.suites.Cases)); err != nil {
		return run, err
	}
	if err := createStorage(rawBasics, basics, StorageOutput, StorageVolume); err != nil {
		return run, err
	}
	mode := runbundle.ExecutionMode(draft.ExecutionMode)
	if mode == "" {
		mode = runbundle.ExecutionModeFull
	}
	if mode == runbundle.ExecutionModeOracleRun {
		for _, c := range prepared.suites.Cases {
			if c.OracleAssets == nil {
				return run, fmt.Errorf("oracle_run requires every prepared case to include oracle/solve.sh")
			}
		}
	} else {
		for index := range prepared.suites.Cases {
			prepared.suites.Cases[index].OracleAssets = nil
			if prepared.suites.Cases[index].Provenance != nil {
				prepared.suites.Cases[index].Provenance.OracleSHA256 = ""
			}
		}
	}
	if s.config.DefinitionPath == "" {
		return run, fmt.Errorf("the bundled Codex definition is unavailable")
	}
	stage, err := os.MkdirTemp(basics.ScratchRoot, "dawn-config-")
	if err != nil {
		return run, fmt.Errorf("stage run configuration: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(stage)) }()
	if err := s.writeRunConfiguration(stage, draft, prepared.auth.mode); err != nil {
		return run, err
	}
	bundle, err := compiler.Compile(compiler.CompileInput{PreparedSuites: &prepared.suites, AgentConfigPath: stage, EvalPath: filepath.Join(stage, "eval.toml"), ExecutionMode: mode, TargetPlatform: basics.TargetPlatform, AgentBudget: agentBudget(draft)})
	if err != nil {
		return run, err
	}
	if err := ctx.Err(); err != nil {
		return run, err
	}
	timings := clonePreparationTimings(prepared.timings)
	return PreparedRun{Bundle: bundle, OutputRoot: basics.OutputRoot, CacheRoot: basics.CacheRoot, Name: basics.Name, PreparationTimings: &timings, Executor: localexecutor.Config{
		DockerBinary: s.config.DockerBinary, DockerContext: basics.DockerContext, ScratchRoot: basics.ScratchRoot,
		VolumeRoot: basics.VolumeRoot, ImageArchiveDir: basics.ImageArchiveDir, AuthMode: prepared.auth.mode,
		AuthFileOverridePath: prepared.auth.file, Env: maps.Clone(prepared.auth.env), TargetPlatform: basics.TargetPlatform,
	}}, nil
}

func agentBudget(draft wizard.Draft) *runbundle.AgentBudget {
	if draft.AgentDeadlineSeconds == 0 && draft.ObservedInputTokens == 0 && draft.ObservedOutputTokens == 0 && draft.ObservedTotalTokens == 0 {
		return nil
	}
	return &runbundle.AgentBudget{
		DeadlineSeconds: draft.AgentDeadlineSeconds, ObservedInputTokens: draft.ObservedInputTokens,
		ObservedOutputTokens: draft.ObservedOutputTokens, ObservedTotalTokens: draft.ObservedTotalTokens,
	}
}

func clonePreparationTimings(timings PreparationTimings) PreparationTimings {
	copy := timings
	if timings.SourceMilliseconds != nil {
		value := *timings.SourceMilliseconds
		copy.SourceMilliseconds = &value
	}
	if timings.ImageMilliseconds != nil {
		value := *timings.ImageMilliseconds
		copy.ImageMilliseconds = &value
	}
	return copy
}

func (s *Session) writeRunConfiguration(stage string, draft wizard.Draft, authMode string) error {
	codex := struct {
		Model    string `toml:"model"`
		Effort   string `toml:"model_reasoning_effort"`
		Approval string `toml:"approval_policy"`
	}{draft.Model, draft.Effort, "never"}
	codexText, err := toml.Marshal(codex)
	if err != nil {
		return fmt.Errorf("encode Codex settings: %w", err)
	}
	agent := struct {
		Kind       string `toml:"kind"`
		Name       string `toml:"name"`
		Definition string `toml:"definition"`
		Mode       string `toml:"mode"`
		Input      struct {
			AuthMode    string   `toml:"auth_mode"`
			Version     string   `toml:"codex_version"`
			Profile     string   `toml:"execution_profile,omitempty"`
			StartupArgs []string `toml:"startup_args"`
			RunArgs     []string `toml:"run_args"`
			ConfigTOML  string   `toml:"config_toml"`
		} `toml:"input"`
	}{Kind: "agent_config", Name: "dawn-codex", Definition: s.config.DefinitionPath, Mode: "direct"}
	agent.Input.AuthMode, agent.Input.Version, agent.Input.Profile = authMode, draft.CodexVersion, draft.ExecutionProfile
	if agent.Input.Version == "" {
		agent.Input.Version = "latest"
	}
	agent.Input.StartupArgs, agent.Input.RunArgs = []string{}, []string{}
	agent.Input.ConfigTOML = string(codexText)
	agentText, err := toml.Marshal(agent)
	if err != nil {
		return fmt.Errorf("encode agent configuration: %w", err)
	}
	evaluation := struct {
		Kind        string `toml:"kind"`
		Name        string `toml:"name"`
		Concurrency int    `toml:"max_concurrency"`
		FailFast    bool   `toml:"fail_fast"`
		Retries     int    `toml:"retry_count"`
		Timeout     int    `toml:"instance_timeout_seconds"`
		Samples     int    `toml:"samples_per_case"`
	}{"eval_config", draft.Name, draft.Concurrency, draft.FailFast, draft.RetryCount, draft.TimeoutSeconds, draft.Samples}
	evalText, err := toml.Marshal(evaluation)
	if err != nil {
		return fmt.Errorf("encode evaluation configuration: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stage, "config.toml"), agentText, 0600); err != nil {
		return fmt.Errorf("write agent configuration: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stage, "eval.toml"), evalText, 0600); err != nil {
		return fmt.Errorf("write evaluation configuration: %w", err)
	}
	return nil
}
