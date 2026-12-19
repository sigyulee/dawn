package runhistory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runresults"
	"dawn.local/dawn/runner/runner-core/store"
)

type manifestRecord struct {
	RunID     string          `json:"run_id"`
	State     domain.RunState `json:"state"`
	CreatedAt *time.Time      `json:"created_at,omitempty"`
	StartedAt *time.Time      `json:"started_at,omitempty"`
	EndedAt   *time.Time      `json:"ended_at,omitempty"`
}

type preparationRecord struct {
	SchemaVersion string `json:"schema_version"`
	SourceMS      *int64 `json:"source_milliseconds,omitempty"`
	ImageMS       *int64 `json:"image_milliseconds,omitempty"`
}

type loadedRunRecords struct {
	Path        string
	Bundle      runbundle.Bundle
	Manifest    manifestRecord
	Results     runresults.Summary
	Attempts    []store.AttemptRecord
	Preparation PreparationTiming
}

func List(ctx context.Context, root string) (History, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return History{}, readError(root, ReadFailureInvalid, err)
	}
	history := History{SchemaVersion: ReportSchemaVersion, Root: absoluteRoot, Runs: []Run{}, Errors: make([]ReadFailure, 0)}
	entries, err := readDirectory(absoluteRoot, maxRunDirectories)
	if err != nil {
		return History{}, err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return History{}, err
		}
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		runPath := filepath.Join(absoluteRoot, entry.Name())
		if !runCandidate(runPath) {
			continue
		}
		run, err := Read(ctx, runPath)
		if err != nil {
			history.Errors = append(history.Errors, failureFromError(runPath, err))
			continue
		}
		history.Runs = append(history.Runs, run)
	}
	sort.Slice(history.Runs, func(i, j int) bool { return history.Runs[i].Path < history.Runs[j].Path })
	uniqueRuns := history.Runs[:0]
	canonicalPathByID := make(map[string]string, len(history.Runs))
	for _, run := range history.Runs {
		canonicalPath, exists := canonicalPathByID[run.ID]
		if exists {
			history.Errors = append(history.Errors, ReadFailure{Path: run.Path, Kind: ReadFailureInvalid, Message: fmt.Sprintf("duplicate run_id %q; canonical copy is %q", run.ID, canonicalPath)})
			continue
		}
		canonicalPathByID[run.ID] = run.Path
		uniqueRuns = append(uniqueRuns, run)
	}
	history.Runs = uniqueRuns
	sort.Slice(history.Runs, func(i, j int) bool {
		if history.Runs[i].CreatedAt.Equal(history.Runs[j].CreatedAt) {
			if history.Runs[i].ID == history.Runs[j].ID {
				return history.Runs[i].Path < history.Runs[j].Path
			}
			return history.Runs[i].ID < history.Runs[j].ID
		}
		return history.Runs[i].CreatedAt.After(history.Runs[j].CreatedAt)
	})
	sort.Slice(history.Errors, func(i, j int) bool { return history.Errors[i].Path < history.Errors[j].Path })
	return history, nil
}

func Read(ctx context.Context, runPath string) (Run, error) {
	if err := ctx.Err(); err != nil {
		return Run{}, err
	}
	absolutePath, err := filepath.Abs(runPath)
	if err != nil {
		return Run{}, readError(runPath, ReadFailureInvalid, err)
	}
	if _, err := readDirectory(absolutePath, maxInstances+16); err != nil {
		return Run{}, err
	}
	var bundle runbundle.Bundle
	if err := readJSONFile(filepath.Join(absolutePath, "internal", "bundle.json"), maxBundleBytes, &bundle); err != nil {
		return Run{}, err
	}
	if bundle.SchemaVersion != runbundle.SchemaVersionV1 {
		return Run{}, readError(filepath.Join(absolutePath, "internal", "bundle.json"), ReadFailureUnsupportedSchema, errors.New("unsupported bundle schema "+bundle.SchemaVersion))
	}
	var manifest manifestRecord
	if err := readJSONFile(filepath.Join(absolutePath, "internal", "manifest.json"), maxManifestBytes, &manifest); err != nil {
		return Run{}, err
	}
	var results runresults.Summary
	if err := readJSONFile(filepath.Join(absolutePath, "results.json"), maxResultsBytes, &results); err != nil {
		return Run{}, err
	}
	attempts, err := readAttempts(ctx, absolutePath, results)
	if err != nil {
		return Run{}, err
	}
	preparation, err := readPreparation(absolutePath)
	if err != nil {
		return Run{}, err
	}
	records := loadedRunRecords{Path: absolutePath, Bundle: bundle, Manifest: manifest, Results: results, Attempts: attempts, Preparation: preparation}
	if err := validateRunRecords(records); err != nil {
		return Run{}, readError(absolutePath, ReadFailureInvalid, err)
	}
	return projectRun(records), nil
}

func readPreparation(runPath string) (PreparationTiming, error) {
	path := filepath.Join(runPath, "internal", "preparation.json")
	var record preparationRecord
	if err := readJSONFile(path, maxPreparationBytes, &record); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PreparationTiming{}, nil
		}
		return PreparationTiming{}, err
	}
	if record.SchemaVersion != "dawn.preparation/v1" {
		return PreparationTiming{}, readError(path, ReadFailureUnsupportedSchema, errors.New("unsupported preparation schema "+record.SchemaVersion))
	}
	if negativePointer(record.SourceMS) || negativePointer(record.ImageMS) {
		return PreparationTiming{}, readError(path, ReadFailureInvalid, errors.New("preparation durations must be non-negative"))
	}
	return PreparationTiming{SourceMS: cloneInt64(record.SourceMS), ImageMS: cloneInt64(record.ImageMS)}, nil
}

func runCandidate(path string) bool {
	for _, candidate := range []string{filepath.Join(path, "internal", "manifest.json"), filepath.Join(path, "internal", "bundle.json"), filepath.Join(path, "results.json")} {
		if _, err := os.Lstat(candidate); err == nil {
			return true
		}
	}
	return false
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func negativePointer(value *int64) bool { return value != nil && *value < 0 }
