package telemetry

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const maxPersistedSnapshotBytes = 128 << 10

type SnapshotReadErrorKind string

const (
	SnapshotReadInvalid  SnapshotReadErrorKind = "invalid"
	SnapshotReadTooLarge SnapshotReadErrorKind = "too_large"
)

type SnapshotReadError struct {
	Path string
	Kind SnapshotReadErrorKind
	Err  error
}

func (e *SnapshotReadError) Error() string {
	return fmt.Sprintf("read telemetry snapshot %q (%s): %v", e.Path, e.Kind, e.Err)
}

func (e *SnapshotReadError) Unwrap() error {
	return e.Err
}

type Observations struct {
	Live  *Snapshot
	Final *Snapshot
}

// BeginAttempt resets current counters before any provisioning work. Telemetry
// is best effort: unavailable storage must not change execution or retry outcomes.
func BeginAttempt(root string, startedAt time.Time) {
	if err := os.MkdirAll(root, 0755); err != nil {
		return
	}
	preservePrevious(filepath.Join(root, Filename))
	preservePrevious(filepath.Join(root, LiveFilename))
	preservePrevious(filepath.Join(root, FinalFilename))
	if err := Write(root, Snapshot{AttemptStartedAt: startedAt, Source: "codex_rollout", Status: StatusUnavailable}); err != nil {
		return
	}
}

func preservePrevious(path string) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	file, err := os.CreateTemp(filepath.Dir(path), "telemetry-previous-*.json")
	if err != nil {
		return
	}
	if err := file.Close(); err != nil {
		return
	}
	if err := os.Rename(path, file.Name()); err != nil {
		return
	}
}

// Write publishes a complete snapshot using an atomic rename in the instance directory.
func Write(root string, snapshot Snapshot) error {
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	statusPath := ""
	switch snapshot.Status {
	case StatusLive, StatusStale:
		statusPath = filepath.Join(root, LiveFilename)
	case StatusFinal:
		statusPath = filepath.Join(root, FinalFilename)
	}
	if statusPath != "" {
		if err := writeAtomic(root, statusPath, data); err != nil {
			return err
		}
	}
	return writeAtomic(root, filepath.Join(root, Filename), data)
}

func ReadObservations(root string) (Observations, error) {
	live, err := readSnapshot(filepath.Join(root, LiveFilename))
	if err != nil {
		return Observations{}, err
	}
	final, err := readSnapshot(filepath.Join(root, FinalFilename))
	if err != nil {
		return Observations{}, err
	}
	return Observations{Live: live, Final: final}, nil
}

func readSnapshot(path string) (*Snapshot, error) {
	pathInfo, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: err}
	}
	if !pathInfo.Mode().IsRegular() {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: fmt.Errorf("not a regular file")}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: err}
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: err}
	}
	if !info.Mode().IsRegular() {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: fmt.Errorf("not a regular file")}
	}
	if !os.SameFile(pathInfo, info) {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: fmt.Errorf("file changed while opening")}
	}
	data, err := io.ReadAll(io.LimitReader(file, maxPersistedSnapshotBytes+1))
	if err != nil {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: err}
	}
	if len(data) > maxPersistedSnapshotBytes {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadTooLarge, Err: fmt.Errorf("snapshot exceeds %d bytes", maxPersistedSnapshotBytes)}
	}
	var snapshot Snapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, &SnapshotReadError{Path: path, Kind: SnapshotReadInvalid, Err: err}
	}
	return &snapshot, nil
}

func writeAtomic(root, path string, data []byte) error {
	file, err := os.CreateTemp(root, ".telemetry-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
