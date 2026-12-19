package localrunner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

const maxAttemptRecordsPerInstance = 4096

func loadRunAttemptRecords(runDir string, instances []store.Instance) ([]store.AttemptRecord, error) {
	records := make([]store.AttemptRecord, 0)
	for _, instance := range instances {
		items, err := loadInstanceAttemptRecords(runDir, instance.RunID, instance.InstanceID)
		if err != nil {
			return nil, err
		}
		records = append(records, items...)
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].StartedAt.Equal(records[j].StartedAt) {
			return records[i].AttemptID < records[j].AttemptID
		}
		return records[i].StartedAt.Before(records[j].StartedAt)
	})
	return records, nil
}

func loadInstanceAttemptRecords(runDir, runID, instanceID string) ([]store.AttemptRecord, error) {
	directory := runfs.AttemptsDir(runDir, instanceID)
	dir, err := os.Open(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read attempts directory %q: %w", directory, err)
	}
	defer dir.Close()
	entries, err := dir.ReadDir(maxAttemptRecordsPerInstance + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read attempts directory %q: %w", directory, err)
	}
	if len(entries) > maxAttemptRecordsPerInstance {
		return nil, &AttemptRecordReadError{Path: directory, Kind: AttemptRecordReadTooLarge, Err: fmt.Errorf("more than %d attempt records", maxAttemptRecordsPerInstance)}
	}
	records := make([]store.AttemptRecord, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(directory, entry.Name(), "attempt.json")
		record, err := readAttemptRecord(path, runID, instanceID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

func readAttemptRecord(path, runID, instanceID string) (store.AttemptRecord, error) {
	body, err := readAttemptRecordBytes(path)
	if err != nil {
		return store.AttemptRecord{}, err
	}
	var record store.AttemptRecord
	if err := json.Unmarshal(body, &record); err != nil {
		return store.AttemptRecord{}, invalidAttemptRecord(path, err)
	}
	if record.SchemaVersion != store.AttemptRecordSchemaVersion {
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("unsupported schema %q", record.SchemaVersion))
	}
	if strings.TrimSpace(record.RunID) == "" || strings.TrimSpace(record.InstanceID) == "" || strings.TrimSpace(record.AttemptID) == "" {
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("run_id, instance_id, and attempt_id are required"))
	}
	if record.RunID != runID || record.InstanceID != instanceID {
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("record identity %q/%q does not match enclosing run/instance %q/%q", record.RunID, record.InstanceID, runID, instanceID))
	}
	if record.AttemptID != filepath.Base(filepath.Dir(path)) {
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("attempt_id does not match directory"))
	}
	if record.StartedAt.IsZero() || record.EndedAt.IsZero() || record.EndedAt.Before(record.StartedAt) {
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("invalid attempt timestamps"))
	}
	if !record.Result.FinalState.IsTerminal() {
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("result final_state must be terminal"))
	}
	if (record.ResolvedProviderModel == nil && record.ResolvedProviderModelSource != "") || (record.ResolvedProviderModel != nil && (strings.TrimSpace(*record.ResolvedProviderModel) == "" || record.ResolvedProviderModelSource != store.ProviderModelSourceResponse)) {
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("resolved provider model provenance is invalid"))
	}
	switch record.Source.Kind {
	case store.AttemptWorkCurrent:
		if record.Source.RunID != "" || record.Source.InstanceID != "" || record.Source.AttemptID != "" {
			return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("current attempt must not declare carried source identity"))
		}
	case store.AttemptWorkCarried:
		if record.Source.RunID == "" || record.Source.InstanceID == "" || record.Source.AttemptID == "" {
			return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("carried source identity is incomplete"))
		}
		if record.Source.AttemptID != record.AttemptID {
			return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("carried source attempt_id does not match record attempt_id"))
		}
		if record.Source.RunID == record.RunID && record.Source.InstanceID == record.InstanceID && record.Source.AttemptID == record.AttemptID {
			return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("carried source identity matches enclosing attempt"))
		}
	default:
		return store.AttemptRecord{}, invalidAttemptRecord(path, fmt.Errorf("unsupported source kind %q", record.Source.Kind))
	}
	return record, nil
}

func invalidAttemptRecord(path string, err error) error {
	return &AttemptRecordReadError{Path: path, Kind: AttemptRecordReadInvalid, Err: err}
}

func overlayStoredResults(results []store.StoredInstanceResult, records []store.AttemptRecord) []store.StoredInstanceResult {
	recordByAttempt := indexAttemptRecords(records)
	out := append([]store.StoredInstanceResult(nil), results...)
	for index := range out {
		if record, ok := recordByAttempt[attemptRecordKey(out[index].InstanceID, out[index].AttemptID)]; ok {
			out[index] = overlayStoredResult(out[index], record)
		}
	}
	return out
}

func indexAttemptRecords(records []store.AttemptRecord) map[string]store.AttemptRecord {
	out := make(map[string]store.AttemptRecord, len(records))
	for _, record := range records {
		out[attemptRecordKey(record.InstanceID, record.AttemptID)] = record
	}
	return out
}

func attemptRecordKey(instanceID, attemptID string) string {
	return instanceID + "\x00" + attemptID
}

func overlayStoredResult(result store.StoredInstanceResult, record store.AttemptRecord) store.StoredInstanceResult {
	result.Usage = usage.Clone(&usage.Metrics{
		InputTokens:       record.Usage.InputTokens.Value,
		OutputTokens:      record.Usage.OutputTokens.Value,
		CachedInputTokens: record.Usage.CachedInputTokens.Value,
		ToolCalls:         record.Usage.ToolCalls.Value,
	})
	result.UsageSources = usage.FieldSources{
		InputTokens:       record.Usage.InputTokens.Source,
		OutputTokens:      record.Usage.OutputTokens.Source,
		CachedInputTokens: record.Usage.CachedInputTokens.Source,
		ToolCalls:         record.Usage.ToolCalls.Source,
	}
	result.Termination = cloneTermination(record.Termination)
	result.ResolvedProviderModel = cloneString(record.ResolvedProviderModel)
	result.ResolvedProviderModelSource = record.ResolvedProviderModelSource
	result.ResolvedContainerPlatform = record.ResolvedContainerPlatform
	return result
}

func storedResultsByInstance(results []store.StoredInstanceResult) map[string]store.StoredInstanceResult {
	out := make(map[string]store.StoredInstanceResult, len(results))
	for _, result := range results {
		out[result.InstanceID] = result
	}
	return out
}
