package runhistory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runresults"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
)

type attemptLocation struct {
	RunID         string
	InstanceID    string
	DirectoryName string
}

func readAttempts(ctx context.Context, runPath string, results runresults.Summary) ([]store.AttemptRecord, error) {
	records := make([]store.AttemptRecord, 0)
	seen := make(map[string]struct{})
	for _, instance := range results.Instances {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !safePathSegment(instance.InstanceID) {
			return nil, readError(runPath, ReadFailureUnsafe, fmt.Errorf("unsafe instance_id %q", instance.InstanceID))
		}
		directory := filepath.Join(runPath, "instances", instance.InstanceID, "attempts")
		entries, err := readDirectory(directory, maxAttemptsPerInstance)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				return nil, readError(filepath.Join(directory, entry.Name()), ReadFailureUnsafe, fmt.Errorf("attempt directory is a symlink"))
			}
			if !entry.IsDir() {
				continue
			}
			if !safePathSegment(entry.Name()) {
				return nil, readError(filepath.Join(directory, entry.Name()), ReadFailureUnsafe, fmt.Errorf("unsafe attempt directory name"))
			}
			path := filepath.Join(directory, entry.Name(), "attempt.json")
			var record store.AttemptRecord
			if err := readJSONFile(path, maxAttemptRecordBytes, &record); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return nil, readError(path, ReadFailureInvalid, fmt.Errorf("attempt directory is missing immutable attempt.json"))
				}
				return nil, err
			}
			if record.SchemaVersion != store.AttemptRecordSchemaVersion {
				return nil, readError(path, ReadFailureUnsupportedSchema, fmt.Errorf("unsupported attempt schema %q", record.SchemaVersion))
			}
			location := attemptLocation{RunID: results.RunID, InstanceID: instance.InstanceID, DirectoryName: entry.Name()}
			if err := validateAttempt(record, location); err != nil {
				return nil, readError(path, ReadFailureInvalid, err)
			}
			key := record.RunID + "\x00" + record.InstanceID + "\x00" + record.AttemptID
			if _, ok := seen[key]; ok {
				return nil, readError(path, ReadFailureInvalid, fmt.Errorf("duplicate run/instance/attempt identity"))
			}
			seen[key] = struct{}{}
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].StartedAt.Equal(records[j].StartedAt) {
			if records[i].InstanceID == records[j].InstanceID {
				return records[i].AttemptID < records[j].AttemptID
			}
			return records[i].InstanceID < records[j].InstanceID
		}
		return records[i].StartedAt.Before(records[j].StartedAt)
	})
	return records, nil
}

func validateAttempt(record store.AttemptRecord, location attemptLocation) error {
	if record.RunID != location.RunID || record.InstanceID != location.InstanceID || record.AttemptID != location.DirectoryName || !safePathSegment(record.AttemptID) {
		return fmt.Errorf("attempt identity does not match its run directory")
	}
	if record.StartedAt.IsZero() || record.EndedAt.IsZero() || record.EndedAt.Before(record.StartedAt) {
		return fmt.Errorf("attempt timestamps are invalid")
	}
	if !knownInstanceState(record.Result.FinalState) || !record.Result.FinalState.IsTerminal() {
		return fmt.Errorf("attempt final_state %q is not a known terminal state", record.Result.FinalState)
	}
	switch record.Source.Kind {
	case store.AttemptWorkCurrent:
		if record.Source.RunID != "" || record.Source.InstanceID != "" || record.Source.AttemptID != "" {
			return fmt.Errorf("current attempt must not declare carried source identity")
		}
	case store.AttemptWorkCarried:
		if record.Source.RunID == "" || record.Source.InstanceID == "" || record.Source.AttemptID == "" {
			return fmt.Errorf("carried attempt source identity is incomplete")
		}
		if record.Source.AttemptID != record.AttemptID {
			return fmt.Errorf("carried source attempt_id does not match record attempt_id")
		}
		if record.Source.RunID == record.RunID && record.Source.InstanceID == record.InstanceID && record.Source.AttemptID == record.AttemptID {
			return fmt.Errorf("carried source identity matches enclosing attempt")
		}
	default:
		return fmt.Errorf("unsupported attempt source kind %q", record.Source.Kind)
	}
	if err := validateAttemptUsage(record.Usage); err != nil {
		return err
	}
	if negativePointer(record.Timing.Provisioning.DurationMS) || negativePointer(record.Timing.Agent.DurationMS) || negativePointer(record.Timing.Grader.DurationMS) {
		return fmt.Errorf("attempt timing duration must be non-negative")
	}
	if record.ResolvedContainerPlatform != "" {
		if _, err := platform.Parse(string(record.ResolvedContainerPlatform)); err != nil {
			return fmt.Errorf("resolved container platform: %w", err)
		}
	}
	if (record.ResolvedProviderModel == nil) != (record.ResolvedProviderModelSource == "") {
		return fmt.Errorf("resolved provider model and provenance must both be present or absent")
	}
	if record.ResolvedProviderModel != nil && (strings.TrimSpace(*record.ResolvedProviderModel) == "" || record.ResolvedProviderModelSource != store.ProviderModelSourceResponse) {
		return fmt.Errorf("resolved provider model provenance is invalid")
	}
	if len(record.Artifacts) > maxAttemptsPerInstance {
		return fmt.Errorf("attempt has more than %d artifact references", maxAttemptsPerInstance)
	}
	return nil
}

func validateAttemptUsage(fields store.AttemptUsage) error {
	values := []store.AttemptUsageField{fields.InputTokens, fields.OutputTokens, fields.CachedInputTokens, fields.TotalTokens, fields.ToolCalls, fields.ReasoningOutputTokens}
	for _, field := range values {
		if field.Value == nil {
			if field.Source != usage.SourceUnknown {
				return fmt.Errorf("missing usage value has a source")
			}
			continue
		}
		if *field.Value < 0 || !knownUsageSource(field.Source) {
			return fmt.Errorf("usage value or source is invalid")
		}
	}
	if fields.CachedInputTokens.Value != nil && fields.InputTokens.Value != nil && *fields.CachedInputTokens.Value > *fields.InputTokens.Value {
		return fmt.Errorf("cached input exceeds input tokens")
	}
	if fields.InputTokens.Value != nil && fields.OutputTokens.Value != nil && fields.TotalTokens.Value != nil && *fields.TotalTokens.Value != *fields.InputTokens.Value+*fields.OutputTokens.Value {
		return fmt.Errorf("total tokens do not equal input plus output")
	}
	return nil
}

func knownUsageSource(source usage.Source) bool {
	switch source {
	case usage.SourceTrajectory, usage.SourceFinalTelemetry, usage.SourceLiveTelemetry, usage.SourceLegacyResult, usage.SourceMixed:
		return true
	default:
		return false
	}
}

func safePathSegment(value string) bool {
	trimmed := strings.TrimSpace(value)
	return trimmed != "" && trimmed == value && filepath.Base(value) == value && value != "." && value != ".."
}
