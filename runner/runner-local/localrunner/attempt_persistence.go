package localrunner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-local/runfs"
)

const maxAttemptRecordBytes = 1 << 20

type AttemptRecordConflictError struct {
	Path string
}

func (e *AttemptRecordConflictError) Error() string {
	return fmt.Sprintf("immutable attempt record already exists with different content: %s", e.Path)
}

type AttemptRecordReadErrorKind string

const (
	AttemptRecordReadInvalid  AttemptRecordReadErrorKind = "invalid"
	AttemptRecordReadTooLarge AttemptRecordReadErrorKind = "too_large"
)

type AttemptRecordReadError struct {
	Path string
	Kind AttemptRecordReadErrorKind
	Err  error
}

func (e *AttemptRecordReadError) Error() string {
	return fmt.Sprintf("read attempt record %q (%s): %v", e.Path, e.Kind, e.Err)
}

func (e *AttemptRecordReadError) Unwrap() error {
	return e.Err
}

func (p *progressStore) persistTerminalAttempt(ctx context.Context, runID, instanceID, attemptID string, result store.InstanceResult, artifacts []store.Artifact, endedAt time.Time, source store.AttemptSource) error {
	runDir, err := p.runDir(runID)
	if err != nil {
		return err
	}
	attempt, err := findAttempt(ctx, p.RunStore, instanceID, attemptID)
	if err != nil {
		return err
	}
	instance, err := p.RunStore.GetInstance(ctx, instanceID)
	if err != nil {
		return err
	}
	record, err := buildAttemptRecord(runDir, instance, attempt, result, artifacts, endedAt, source)
	if err != nil {
		return err
	}
	return writeJSONImmutable(runfs.AttemptResultPath(runDir, instanceID, attemptID), record)
}

func (p *progressStore) persistCarriedAttempts(runID, instanceID string, sourceAttempts []store.AttemptRecord) error {
	if len(sourceAttempts) == 0 {
		return nil
	}
	runDir, err := p.runDir(runID)
	if err != nil {
		return err
	}
	for _, sourceRecord := range sourceAttempts {
		record := sourceRecord
		source := store.AttemptSource{Kind: store.AttemptWorkCarried, RunID: sourceRecord.RunID, InstanceID: sourceRecord.InstanceID, AttemptID: sourceRecord.AttemptID}
		if sourceRecord.Source.Kind == store.AttemptWorkCarried {
			source = sourceRecord.Source
		}
		record.RunID = runID
		record.InstanceID = instanceID
		record.Source = source
		if err := writeJSONImmutable(runfs.AttemptResultPath(runDir, instanceID, record.AttemptID), record); err != nil {
			return err
		}
	}
	return nil
}

func findAttempt(ctx context.Context, runStore store.RunStore, instanceID, attemptID string) (store.Attempt, error) {
	attempts, err := runStore.ListInstanceAttempts(ctx, instanceID)
	if err != nil {
		return store.Attempt{}, err
	}
	for _, attempt := range attempts {
		if attempt.AttemptID == attemptID {
			return attempt, nil
		}
	}
	return store.Attempt{}, fmt.Errorf("attempt %s for instance %s: %w", attemptID, instanceID, store.ErrNotFound)
}

func readAttemptRecordBytes(path string) ([]byte, error) {
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !pathInfo.Mode().IsRegular() {
		return nil, &AttemptRecordReadError{Path: path, Kind: AttemptRecordReadInvalid, Err: fmt.Errorf("not a regular file")}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil {
		return nil, &AttemptRecordReadError{Path: path, Kind: AttemptRecordReadInvalid, Err: err}
	}
	if !os.SameFile(pathInfo, openedInfo) {
		return nil, &AttemptRecordReadError{Path: path, Kind: AttemptRecordReadInvalid, Err: fmt.Errorf("file changed while opening")}
	}
	body, err := io.ReadAll(io.LimitReader(file, maxAttemptRecordBytes+1))
	if err != nil {
		return nil, &AttemptRecordReadError{Path: path, Kind: AttemptRecordReadInvalid, Err: err}
	}
	if len(body) > maxAttemptRecordBytes {
		return nil, &AttemptRecordReadError{Path: path, Kind: AttemptRecordReadTooLarge, Err: fmt.Errorf("record exceeds %d bytes", maxAttemptRecordBytes)}
	}
	return body, nil
}

func writeJSONImmutable(path string, payload store.AttemptRecord) error {
	body, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal immutable attempt record %q: %w", path, err)
	}
	body = append(body, '\n')
	if len(body) > maxAttemptRecordBytes {
		return &AttemptRecordReadError{Path: path, Kind: AttemptRecordReadTooLarge, Err: fmt.Errorf("record exceeds %d bytes", maxAttemptRecordBytes)}
	}
	if existing, err := readAttemptRecordBytes(path); err == nil {
		if bytes.Equal(existing, body) {
			return nil
		}
		return &AttemptRecordConflictError{Path: path}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read immutable attempt record %q: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create attempt record directory: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".attempt-*")
	if err != nil {
		return fmt.Errorf("create attempt record temp file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(body); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write attempt record temp file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close attempt record temp file: %w", err)
	}
	if err := os.Link(temporaryPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			existing, readErr := readAttemptRecordBytes(path)
			if readErr == nil && bytes.Equal(existing, body) {
				return nil
			}
			return &AttemptRecordConflictError{Path: path}
		}
		return fmt.Errorf("publish immutable attempt record %q: %w", path, err)
	}
	return nil
}
