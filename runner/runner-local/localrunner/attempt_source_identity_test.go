package localrunner

import (
	"errors"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func TestLoadRunAttemptRecords_rejects_context_or_source_identity_mismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*store.AttemptRecord)
	}{
		{name: "foreign enclosing run", mutate: func(record *store.AttemptRecord) { record.RunID = "foreign-run" }},
		{name: "foreign enclosing instance", mutate: func(record *store.AttemptRecord) { record.InstanceID = "foreign-instance" }},
		{name: "current record with source identity", mutate: func(record *store.AttemptRecord) {
			record.Source = store.AttemptSource{Kind: store.AttemptWorkCurrent, RunID: "foreign-run", InstanceID: "foreign-instance", AttemptID: record.AttemptID}
		}},
		{name: "carried record with mismatched source attempt", mutate: func(record *store.AttemptRecord) {
			record.Source = store.AttemptSource{Kind: store.AttemptWorkCarried, RunID: "source-run", InstanceID: "source-instance", AttemptID: "another-attempt"}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Given
			runDir := t.TempDir()
			record := validAttemptRecordForReader("expected-run", "expected-instance", "attempt-a")
			test.mutate(&record)
			path := runfs.AttemptResultPath(runDir, "expected-instance", "attempt-a")
			if err := writeJSONImmutable(path, record); err != nil {
				t.Fatalf("write attempt record: %v", err)
			}

			// When
			_, err := loadRunAttemptRecords(runDir, []store.Instance{{RunID: "expected-run", InstanceID: "expected-instance"}})

			// Then
			var readErr *AttemptRecordReadError
			if !errors.As(err, &readErr) || readErr.Kind != AttemptRecordReadInvalid {
				t.Fatalf("mismatched attempt identity was accepted: %T %v", err, err)
			}
		})
	}
}

func TestLoadRunAttemptRecords_rejects_self_carried_source_identity(t *testing.T) {
	// Given
	runDir := t.TempDir()
	record := validAttemptRecordForReader("run", "instance", "attempt-a")
	record.Source = store.AttemptSource{
		Kind:       store.AttemptWorkCarried,
		RunID:      record.RunID,
		InstanceID: record.InstanceID,
		AttemptID:  record.AttemptID,
	}
	if err := writeJSONImmutable(runfs.AttemptResultPath(runDir, record.InstanceID, record.AttemptID), record); err != nil {
		t.Fatalf("write self-carried attempt record: %v", err)
	}

	// When
	_, err := loadRunAttemptRecords(runDir, []store.Instance{{RunID: record.RunID, InstanceID: record.InstanceID}})

	// Then
	var readErr *AttemptRecordReadError
	if !errors.As(err, &readErr) || readErr.Kind != AttemptRecordReadInvalid {
		t.Fatalf("self-carried attempt record was accepted: %T %v", err, err)
	}
}

func TestLoadRunAttemptRecords_accepts_chained_carried_source_identity(t *testing.T) {
	// Given
	runDir := t.TempDir()
	record := validAttemptRecordForReader("target-run", "target-instance", "attempt-a")
	record.Source = store.AttemptSource{
		Kind:       store.AttemptWorkCarried,
		RunID:      "original-run",
		InstanceID: "original-instance",
		AttemptID:  "attempt-a",
	}
	if err := writeJSONImmutable(runfs.AttemptResultPath(runDir, record.InstanceID, record.AttemptID), record); err != nil {
		t.Fatalf("write carried attempt record: %v", err)
	}

	// When
	records, err := loadRunAttemptRecords(runDir, []store.Instance{{RunID: record.RunID, InstanceID: record.InstanceID}})

	// Then
	if err != nil || len(records) != 1 || records[0].Source != record.Source {
		t.Fatalf("valid chained carried identity rejected: records=%+v err=%v", records, err)
	}
}

func validAttemptRecordForReader(runID, instanceID, attemptID string) store.AttemptRecord {
	startedAt := time.Unix(100, 0).UTC()
	return store.AttemptRecord{
		SchemaVersion: store.AttemptRecordSchemaVersion,
		RunID:         runID,
		InstanceID:    instanceID,
		AttemptID:     attemptID,
		Source:        store.AttemptSource{Kind: store.AttemptWorkCurrent},
		StartedAt:     startedAt,
		EndedAt:       startedAt.Add(time.Second),
		Result:        store.InstanceResult{FinalState: domain.InstanceStateSucceeded},
	}
}
