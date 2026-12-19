package app

import (
	"fmt"
	"io"
	"strings"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func localWorkerCount(maxConcurrency int) (int, error) {
	if maxConcurrency <= 0 {
		return 0, fmt.Errorf("compiled bundle resolved_snapshot.execution.max_concurrency must be > 0; got %d", maxConcurrency)
	}
	return maxConcurrency, nil
}

func buildRunConfirmationSpec(agentName, runID, outputDir, resumeFromDir string, authPreview []localexecutor.AuthPreview, pruneBuiltImage int, executionMode runbundle.ExecutionMode, resumeWarning *resumeWarningSummary) runConfirmationSpec {
	spec := runConfirmationSpec{
		AgentName:       strings.TrimSpace(agentName),
		RunID:           strings.TrimSpace(runID),
		OutputDir:       strings.TrimSpace(outputDir),
		ResumeFromDir:   strings.TrimSpace(resumeFromDir),
		PruneBuiltImage: pruneBuiltImage,
		ExecutionMode:   executionMode,
		ResumeWarning:   resumeWarning,
	}
	for _, item := range authPreview {
		authItem := runConfirmationAuthItem{
			Requirement: strings.TrimSpace(item.RequiredEnv),
		}
		switch item.Mode {
		case localexecutor.AuthPreviewModeAPIKey:
			authItem.Method = "API key"
			if item.RequiredEnv == "CODEX_API_KEY" {
				authItem.Method = "Codex API key"
			}
			authItem.Source = fmt.Sprintf("%s environment variable", strings.TrimSpace(item.RequiredEnv))
		case localexecutor.AuthPreviewModeAccessToken:
			authItem.Method = "Codex access token"
			authItem.Source = "CODEX_ACCESS_TOKEN environment variable"
		case localexecutor.AuthPreviewModeOAuth:
			switch strings.TrimSpace(item.SourceKind) {
			case "home_file", "override_file":
				authItem.Method = "OAuth credential file"
				authItem.FilePath = strings.TrimSpace(item.SourceLabel)
				authItem.Source = fmt.Sprintf("fallback for %s", strings.TrimSpace(item.RequiredEnv))
			case "macos_keychain":
				authItem.Method = "OAuth credential"
				authItem.Source = fmt.Sprintf("macOS Keychain item %q", strings.TrimSpace(item.SourceLabel))
			default:
				authItem.Method = "OAuth credential"
				authItem.Source = strings.TrimSpace(item.SourceLabel)
			}
		default:
			authItem.Method = strings.TrimSpace(item.RequiredEnv)
		}
		spec.Auth = append(spec.Auth, authItem)
	}
	if len(spec.Auth) == 0 {
		spec.Auth = append(spec.Auth, runConfirmationAuthItem{
			Method: "No agent auth declared",
		})
	}
	return spec
}

func resolveExecutionMode(dryRun, oracleRun bool) (runbundle.ExecutionMode, error) {
	switch {
	case dryRun && oracleRun:
		return "", fmt.Errorf("--dry-run and --oracle-run cannot be used together")
	case oracleRun:
		return runbundle.ExecutionModeOracleRun, nil
	case dryRun:
		return runbundle.ExecutionModeDryRun, nil
	default:
		return runbundle.ExecutionModeFull, nil
	}
}

func printResumeWarning(out io.Writer, summary resumeWarningSummary) {
	for _, line := range resumeWarningLines(summary) {
		fmt.Fprintf(out, "[resume] %s\n", line)
	}
}
