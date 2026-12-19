package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-local/runfs"
)

type runSourceMode string

const (
	runSourceModeFresh          runSourceMode = "fresh"
	runSourceModeResumeExact    runSourceMode = "resume_exact"
	runSourceModeResumeOverride runSourceMode = "resume_override"
)

func resolveResumeMode(resumeFromDir, raw string) (runnerapi.ResumeMode, error) {
	mode := runnerapi.ResumeMode(strings.TrimSpace(raw))
	if strings.TrimSpace(resumeFromDir) == "" {
		if mode != runnerapi.DefaultResumeMode() {
			return "", fmt.Errorf("--resume-mode requires --resume-from")
		}
		return runnerapi.DefaultResumeMode(), nil
	}
	if err := mode.Validate(); err != nil {
		return "", fmt.Errorf("invalid --resume-mode: %w", err)
	}
	return mode, nil
}

func classifyRunSourceMode(resumeFromDir, suitePath, agentConfigPath, evalPath string) (runSourceMode, error) {
	resumeFrom := strings.TrimSpace(resumeFromDir)
	suite := strings.TrimSpace(suitePath)
	agentConfig := strings.TrimSpace(agentConfigPath)
	eval := strings.TrimSpace(evalPath)
	hasOverride := suite != "" || agentConfig != "" || eval != ""

	if resumeFrom == "" {
		if suite == "" {
			return "", fmt.Errorf("--suite is required")
		}
		if agentConfig == "" {
			return "", fmt.Errorf("--agent-config is required")
		}
		if eval == "" {
			return "", fmt.Errorf("--eval is required")
		}
		return runSourceModeFresh, nil
	}
	if !hasOverride {
		return runSourceModeResumeExact, nil
	}
	if suite == "" || agentConfig == "" || eval == "" {
		return "", fmt.Errorf("--resume-from with updated inputs requires --suite, --agent-config, and --eval")
	}
	return runSourceModeResumeOverride, nil
}

func validateRunSourceFlags(resumeFromDir, suitePath, agentConfigPath, evalPath string) error {
	_, err := classifyRunSourceMode(resumeFromDir, suitePath, agentConfigPath, evalPath)
	return err
}

func validateExecutionModeForRunSource(resumeFromDir, suitePath, agentConfigPath, evalPath string, executionMode runbundle.ExecutionMode) error {
	sourceMode, err := classifyRunSourceMode(resumeFromDir, suitePath, agentConfigPath, evalPath)
	if err != nil {
		return err
	}
	if sourceMode == runSourceModeResumeExact && executionMode != runbundle.ExecutionModeFull {
		return fmt.Errorf(
			"%s requires --suite, --agent-config, and --eval when used with --resume-from",
			executionModeFlagName(executionMode),
		)
	}
	return nil
}

var bundleControlFlagNames = []string{
	"target-platform", "agent-deadline-seconds", "observed-input-tokens", "observed-output-tokens",
	"observed-total-tokens", "execution-profile", "codex-version",
}

func flagWasSet(flags *flag.FlagSet, name string) bool {
	set := false
	flags.Visit(func(item *flag.Flag) {
		if item.Name == name {
			set = true
		}
	})
	return set
}

func visitedBundleControlFlags(flags *flag.FlagSet) map[string]bool {
	visited := make(map[string]bool)
	flags.Visit(func(item *flag.Flag) {
		for _, name := range bundleControlFlagNames {
			if item.Name == name {
				visited[name] = true
				break
			}
		}
	})
	return visited
}

func validateExactResumeControlOverrides(mode runSourceMode, visited map[string]bool) error {
	if mode != runSourceModeResumeExact || len(visited) == 0 {
		return nil
	}
	for _, name := range bundleControlFlagNames {
		if visited[name] {
			return fmt.Errorf("--%s cannot change an exact resume; provide current --suite, --agent-config, and --eval inputs to create an override resume", name)
		}
	}
	return nil
}

func runAgentBudget(deadline int, observedInput, observedOutput, observedTotal int64) (*runbundle.AgentBudget, error) {
	if deadline < 0 {
		return nil, fmt.Errorf("--agent-deadline-seconds must be >= 0")
	}
	if observedInput < 0 || observedOutput < 0 || observedTotal < 0 {
		return nil, fmt.Errorf("observed token stops must be >= 0")
	}
	if deadline == 0 && observedInput == 0 && observedOutput == 0 && observedTotal == 0 {
		return nil, nil
	}
	return &runbundle.AgentBudget{DeadlineSeconds: deadline, ObservedInputTokens: observedInput, ObservedOutputTokens: observedOutput, ObservedTotalTokens: observedTotal}, nil
}

func executionModeFlagName(mode runbundle.ExecutionMode) string {
	switch mode {
	case runbundle.ExecutionModeDryRun:
		return "--dry-run"
	case runbundle.ExecutionModeOracleRun:
		return "--oracle-run"
	default:
		return "execution mode override"
	}
}

func resumeBundlePolicyForMode(mode runSourceMode) runnerapi.ResumeBundlePolicy {
	switch mode {
	case runSourceModeResumeOverride:
		return runnerapi.ResumeBundlePolicyAllowMismatch
	case runSourceModeFresh, runSourceModeResumeExact:
		return runnerapi.ResumeBundlePolicyExact
	default:
		return runnerapi.ResumeBundlePolicyExact
	}
}

func isResumeMode(mode runSourceMode) bool {
	return mode == runSourceModeResumeExact || mode == runSourceModeResumeOverride
}

func isOverrideResumeMode(mode runSourceMode) bool {
	return mode == runSourceModeResumeOverride
}

func validateRunSourceMode(mode runSourceMode) error {
	switch mode {
	case runSourceModeFresh, runSourceModeResumeExact, runSourceModeResumeOverride:
		return nil
	default:
		return fmt.Errorf("invalid run source mode %q", mode)
	}
}

func savedRunBundlePath(runDir string) string {
	return runfs.BundlePath(strings.TrimSpace(runDir))
}

func loadSavedRunBundle(runDir string) (runbundle.Bundle, error) {
	path := savedRunBundlePath(runDir)
	body, err := os.ReadFile(path)
	if err != nil {
		return runbundle.Bundle{}, fmt.Errorf("read source bundle for resume: %w", err)
	}
	var bundle runbundle.Bundle
	if err := json.Unmarshal(body, &bundle); err != nil {
		return runbundle.Bundle{}, fmt.Errorf("decode source bundle for resume: %w", err)
	}
	return bundle, nil
}

func defaultRunID() (string, error) {
	now := time.Now().UTC().Format("20060102_150405")
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", fmt.Errorf("generate run id suffix: %w", err)
	}
	return fmt.Sprintf("run_%s_%s", now, hex.EncodeToString(suffix[:])), nil
}

func resolveOutputDir(raw, runID string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = runfs.RunDir(".", runID)
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve output dir %q: %w", trimmed, err)
	}
	if info, statErr := os.Stat(absPath); statErr == nil {
		if info.IsDir() {
			return "", fmt.Errorf("--output %q already exists", absPath)
		}
		return "", fmt.Errorf("--output %q already exists and is not a directory", absPath)
	} else if !os.IsNotExist(statErr) {
		return "", fmt.Errorf("stat --output %q: %w", absPath, statErr)
	}
	return absPath, nil
}

func resolveResumeFromDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve --resume-from %q: %w", trimmed, err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", fmt.Errorf("stat --resume-from %q: %w", absPath, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("--resume-from %q must be a directory", absPath)
	}
	for _, required := range []string{
		runfs.BundlePath(absPath),
		runfs.ProgressPath(absPath),
	} {
		requiredInfo, statErr := os.Stat(required)
		if statErr != nil {
			return "", fmt.Errorf("--resume-from %q is missing %s: %w", absPath, filepath.Base(required), statErr)
		}
		if requiredInfo.IsDir() {
			return "", fmt.Errorf("--resume-from %q has directory where file is required: %s", absPath, required)
		}
	}
	return absPath, nil
}

func validateRunDirRelationship(outputDir, resumeFromDir string) error {
	trimmedOutput := strings.TrimSpace(outputDir)
	trimmedResume := strings.TrimSpace(resumeFromDir)
	if trimmedOutput == "" || trimmedResume == "" {
		return nil
	}
	if trimmedOutput == trimmedResume {
		return fmt.Errorf("--output and --resume-from must refer to different directories")
	}
	outputWithSep := trimmedOutput + string(os.PathSeparator)
	resumeWithSep := trimmedResume + string(os.PathSeparator)
	if strings.HasPrefix(outputWithSep, resumeWithSep) {
		return fmt.Errorf("--output must not be nested inside --resume-from")
	}
	if strings.HasPrefix(resumeWithSep, outputWithSep) {
		return fmt.Errorf("--resume-from must not be nested inside --output")
	}
	return nil
}
