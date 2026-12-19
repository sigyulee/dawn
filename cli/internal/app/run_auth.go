package app

import (
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func runAuthSelection(bundle runbundle.Bundle, requested, authFile string) (string, error) {
	mode := strings.TrimSpace(requested)
	if mode == "" && bundle.ResolvedSnapshot.Agent.Definition.Manifest.Name == "codex" {
		if strings.TrimSpace(authFile) != "" {
			mode = "auth_json"
		} else {
			mode, _ = bundle.ResolvedSnapshot.Agent.Config.Input["auth_mode"].(string)
		}
	}
	if err := validateAuthMode(mode); err != nil {
		return "", err
	}
	return mode, nil
}

func (a *App) confirmRunRequest(prepared preparedRunBundle, request localRunRequest) error {
	bundle := request.Submit.Bundle
	executionMode := bundle.ResolvedSnapshot.Execution.Mode
	var err error
	if executionMode == runbundle.ExecutionModeOracleRun && strings.TrimSpace(request.Executor.AuthFileOverridePath) != "" {
		return fmt.Errorf("--auth-file-path is not supported with --oracle-run")
	}
	if strings.TrimSpace(request.Executor.AuthFileOverridePath) != "" {
		localCredentials := bundle.ResolvedSnapshot.Agent.Definition.Manifest.Auth.LocalCredentials
		if len(localCredentials) != 1 {
			return fmt.Errorf("--auth-file-path requires the selected agent definition to declare exactly one auth.local_credentials entry; found %d", len(localCredentials))
		}
	}
	requiredAgentEnv := []string(nil)
	if executionMode != runbundle.ExecutionModeOracleRun {
		requiredAgentEnv, err = agentdef.ResolveRequiredEnvForConfigSpec(bundle.ResolvedSnapshot.Agent.Definition, bundle.ResolvedSnapshot.Agent.Config)
		if err != nil {
			return fmt.Errorf("resolve required agent auth: %w", err)
		}
	}

	useInteractiveConfirmation := !request.NonInteractive && shouldConfirmRun(a.stderr)
	if prepared.ResumeWarning != nil && !useInteractiveConfirmation {
		printResumeWarning(a.stderr, *prepared.ResumeWarning)
	}
	if useInteractiveConfirmation {
		authPreview := []localexecutor.AuthPreview(nil)
		if executionMode != runbundle.ExecutionModeOracleRun {
			authPreview, err = localexecutor.PreviewSelectedAuth(
				request.Executor.AuthMode,
				request.Executor.Env,
				requiredAgentEnv,
				bundle.ResolvedSnapshot.Agent.Definition.Manifest.Auth.LocalCredentials,
				strings.TrimSpace(request.Executor.AuthFileOverridePath),
			)
			if err != nil {
				return err
			}
		}
		confirmed, err := launchRunConfirmation(
			a.stderr,
			buildRunConfirmationSpec(
				bundle.ResolvedSnapshot.Agent.Definition.Manifest.Name,
				request.Submit.RunID,
				request.Submit.OutputDir,
				request.Submit.ResumeFromDir,
				authPreview,
				request.PruneEvery,
				executionMode,
				prepared.ResumeWarning,
			),
		)
		if err != nil {
			return err
		}
		if !confirmed {
			return fmt.Errorf("run canceled before submission")
		}
	}

	return nil
}
