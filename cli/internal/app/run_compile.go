package app

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/remotesuite"
	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

type runBundleInput struct {
	SuitePath        string
	SuiteGit         *runbundle.SuiteGitRef
	PreparedSuites   *compiler.PreparedSuites
	AgentConfigPath  string
	EvalPath         string
	ExecutionMode    runbundle.ExecutionMode
	ResumeFromDir    string
	NonInteractive   bool
	TargetPlatform   platform.Target
	AgentBudget      *runbundle.AgentBudget
	ExecutionProfile string
	CodexVersion     string
	AuthMode         string
	AuthFilePath     string
}

func (a *App) compileRunBundle(in runBundleInput) (runbundle.Bundle, error) {
	compileProgress := newCompileProgressReporter(a.stdout, a.stderr, in.NonInteractive)
	if in.NonInteractive {
		fmt.Fprintln(a.stdout, "[compile] start")
	}
	bundle, err := compileBundle(compiler.CompileInput{
		SuitePath:       in.SuitePath,
		PreparedSuites:  in.PreparedSuites,
		AgentConfigPath: in.AgentConfigPath,
		EvalPath:        in.EvalPath,
		ExecutionMode:   in.ExecutionMode,
		TargetPlatform:  in.TargetPlatform,
		AgentBudget:     in.AgentBudget,
		SubmitProjectID: defaultLocalProjectID,
		Progress:        compileProgress.Update,
	})
	if err != nil {
		compileProgress.Finish(false)
		return runbundle.Bundle{}, fmt.Errorf("compile bundle: %w", err)
	}
	bundle, err = applyCodexRunControls(bundle, in)
	if err != nil {
		compileProgress.Finish(false)
		return runbundle.Bundle{}, err
	}
	if in.SuiteGit != nil {
		bundle.Source.SuiteGit = &runbundle.SuiteGitRef{
			RepoURL:        in.SuiteGit.RepoURL,
			ResolvedCommit: in.SuiteGit.ResolvedCommit,
			Subdir:         in.SuiteGit.Subdir,
		}
		if err := runbundle.Validate(bundle); err != nil {
			compileProgress.Finish(false)
			return runbundle.Bundle{}, fmt.Errorf("compile bundle: bundle validation failed after applying remote suite metadata: %w", err)
		}
	}
	compileProgress.Finish(true)
	return bundle, nil
}

func applyCodexRunControls(bundle runbundle.Bundle, in runBundleInput) (runbundle.Bundle, error) {
	profile := strings.TrimSpace(in.ExecutionProfile)
	version := strings.TrimSpace(in.CodexVersion)
	if profile == "" && version == "" {
		return bundle, nil
	}
	if bundle.ResolvedSnapshot.Agent.Definition.Manifest.Name != "codex" {
		return runbundle.Bundle{}, fmt.Errorf("--execution-profile and --codex-version require the Codex agent definition")
	}
	config := bundle.ResolvedSnapshot.Agent.Config
	if config.Mode != agentdef.ConfigModeDirect {
		return runbundle.Bundle{}, fmt.Errorf("--execution-profile and --codex-version require a direct Codex agent config")
	}
	config.Input = maps.Clone(config.Input)
	if config.Input == nil {
		config.Input = make(map[string]any)
	}
	if profile != "" {
		config.Input["execution_profile"] = profile
	}
	if version != "" {
		config.Input["codex_version"] = version
	}
	effectiveProfile, _ := config.Input["execution_profile"].(string)
	if strings.TrimSpace(effectiveProfile) == "clean" {
		authMode := strings.TrimSpace(in.AuthMode)
		if authMode == "" && strings.TrimSpace(in.AuthFilePath) != "" {
			authMode = "auth_json"
		}
		if authMode == "" {
			authMode, _ = config.Input["auth_mode"].(string)
		}
		if authMode != "auth_json" {
			return runbundle.Bundle{}, fmt.Errorf("clean execution profile requires --auth-mode auth_json or --auth-file-path")
		}
		config.Input["auth_mode"] = "auth_json"
	}
	normalized, err := agentdef.ValidateAndNormalizeConfigSpec(bundle.ResolvedSnapshot.Agent.Definition, config)
	if err != nil {
		return runbundle.Bundle{}, fmt.Errorf("apply Codex execution controls: %w", err)
	}
	bundle.ResolvedSnapshot.Agent.Config = normalized
	if err := runbundle.Validate(bundle); err != nil {
		return runbundle.Bundle{}, fmt.Errorf("validate bundle after Codex execution controls: %w", err)
	}
	return bundle, nil
}

type resolvedSuiteInput struct {
	LocalPath      string
	SuiteGit       *runbundle.SuiteGitRef
	PreparedSuites *compiler.PreparedSuites
}

func (a *App) resolveSuiteInput(ctx context.Context, suitePath string) (resolvedSuiteInput, error) {
	return a.resolveSuiteWithCache(ctx, remotesuite.ResolveInput{Suite: suitePath})
}

func (a *App) resolveSuiteWithCache(ctx context.Context, in remotesuite.ResolveInput) (resolvedSuiteInput, error) {
	suitePath := in.Suite
	trimmedSuite := strings.TrimSpace(suitePath)
	if !remotesuite.IsRemoteSuite(trimmedSuite) {
		return resolvedSuiteInput{LocalPath: suitePath}, nil
	}

	result, err := resolveRemoteSuite(ctx, remotesuite.ResolveInput{
		Suite:     trimmedSuite,
		CacheRoot: in.CacheRoot,
	})
	if err != nil {
		return resolvedSuiteInput{}, err
	}
	return resolvedSuiteInput{
		LocalPath: result.LocalPath,
		SuiteGit:  result.SuiteGit,
	}, nil
}

func (a *App) loadSavedResumeBundle(runDir string, nonInteractive bool) (runbundle.Bundle, error) {
	path := savedRunBundlePath(runDir)
	if nonInteractive {
		fmt.Fprintf(a.stdout, "[resume] loading %s\n", path)
	}
	bundle, err := loadSavedRunBundle(runDir)
	if err != nil {
		return runbundle.Bundle{}, err
	}
	return bundle, nil
}

func resolveAgentServerBinary(raw string) (string, localexecutor.AgentServerBinaryProvider, error) {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		return trimmed, nil, nil
	}
	provider, err := newAgentServerBinaryProvider()
	if err != nil {
		return "", nil, fmt.Errorf("resolve embedded agent-server provider: %w", err)
	}
	return "", provider, nil
}
