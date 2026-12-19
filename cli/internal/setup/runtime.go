package setup

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/platform"
)

var exactCodexVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)

func validateRuntime(draft wizard.Draft, caseCount int) error {
	if strings.TrimSpace(draft.Model) == "" || strings.TrimSpace(draft.Effort) == "" {
		return fmt.Errorf("model and reasoning effort are required")
	}
	if draft.Samples < 1 || draft.Samples > 1_000_000/max(1, caseCount) {
		return fmt.Errorf("samples must be positive and produce at most 1,000,000 total instances")
	}
	if draft.TimeoutSeconds < 1 || int64(draft.TimeoutSeconds) > math.MaxInt64/int64(time.Second) {
		return fmt.Errorf("timeout must be positive and fit a Go duration")
	}
	if draft.RetryCount < 0 {
		return fmt.Errorf("retry count must be nonnegative")
	}
	if _, err := platform.ParseTarget(string(draft.TargetPlatform)); err != nil {
		return fmt.Errorf("target platform: %w", err)
	}
	if draft.AgentDeadlineSeconds < 0 || int64(draft.AgentDeadlineSeconds) > math.MaxInt64/int64(time.Second) {
		return fmt.Errorf("agent deadline must be nonnegative and fit a Go duration")
	}
	if draft.ObservedInputTokens < 0 || draft.ObservedOutputTokens < 0 || draft.ObservedTotalTokens < 0 {
		return fmt.Errorf("observed token stops must be nonnegative")
	}
	profile := strings.TrimSpace(draft.ExecutionProfile)
	if profile == "" {
		profile = "ordinary"
	}
	if profile != "ordinary" && profile != "clean" {
		return fmt.Errorf("execution profile must be ordinary or clean")
	}
	version := strings.TrimSpace(draft.CodexVersion)
	if version == "" {
		return fmt.Errorf("Codex version is required")
	}
	if profile == "clean" {
		if draft.AuthMode != wizard.AuthFile {
			return fmt.Errorf("clean execution profile requires auth.json")
		}
		if !exactCodexVersionPattern.MatchString(version) {
			return fmt.Errorf("clean execution profile requires an exact numeric Codex version")
		}
	}
	switch draft.ExecutionMode {
	case "", "full", "dry_run", "oracle_run":
		return nil
	default:
		return fmt.Errorf("execution mode must be full, dry_run, or oracle_run")
	}
}
