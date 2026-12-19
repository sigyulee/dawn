package telemetry

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWrite_retains_latest_live_and_final_observations(t *testing.T) {
	// Given
	root := t.TempDir()
	live := Snapshot{Status: StatusLive, Tokens: TokenUsage{InputTokens: telemetryInt64Pointer(10)}}
	final := Snapshot{Status: StatusFinal, Tokens: TokenUsage{OutputTokens: telemetryInt64Pointer(5)}}

	// When
	if err := Write(root, live); err != nil {
		t.Fatalf("write live telemetry: %v", err)
	}
	if err := Write(root, final); err != nil {
		t.Fatalf("write final telemetry: %v", err)
	}
	observations, err := ReadObservations(root)

	// Then
	if err != nil {
		t.Fatalf("read observations: %v", err)
	}
	if observations.Live == nil || observations.Live.Tokens.InputTokens == nil || *observations.Live.Tokens.InputTokens != 10 {
		t.Fatalf("live observation lost: %+v", observations.Live)
	}
	if observations.Final == nil || observations.Final.Tokens.OutputTokens == nil || *observations.Final.Tokens.OutputTokens != 5 {
		t.Fatalf("final observation lost: %+v", observations.Final)
	}
}

func TestReadObservations_rejects_oversized_snapshot_with_typed_error(t *testing.T) {
	// Given
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, LiveFilename), make([]byte, maxPersistedSnapshotBytes+1), 0o600); err != nil {
		t.Fatalf("write oversized telemetry: %v", err)
	}

	// When
	_, err := ReadObservations(root)

	// Then
	var sizeErr *SnapshotReadError
	if !errors.As(err, &sizeErr) || sizeErr.Kind != SnapshotReadTooLarge {
		t.Fatalf("expected typed too-large error, got %T %v", err, err)
	}
}

func TestReadObservations_rejects_symlinked_snapshot(t *testing.T) {
	// Given
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte(`{"status":"live"}`), 0o600); err != nil {
		t.Fatalf("write outside snapshot: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, LiveFilename)); err != nil {
		t.Fatalf("symlink snapshot: %v", err)
	}

	// When
	_, err := ReadObservations(root)

	// Then
	var readErr *SnapshotReadError
	if !errors.As(err, &readErr) || readErr.Kind != SnapshotReadInvalid {
		t.Fatalf("symlinked telemetry accepted: %T %v", err, err)
	}
}

func telemetryInt64Pointer(value int64) *int64 {
	return &value
}
