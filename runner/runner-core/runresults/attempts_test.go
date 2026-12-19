package runresults

import (
	"errors"
	"math"
	"testing"

	"dawn.local/dawn/runner/runner-core/store"
)

func TestBuildWithAttempts_saturates_usage_totals_instead_of_overflowing(t *testing.T) {
	// Given
	attempts := []store.AttemptRecord{
		{RunID: "run", InstanceID: "instance", AttemptID: "attempt-1", Source: store.AttemptSource{Kind: store.AttemptWorkCurrent}, Usage: store.AttemptUsage{InputTokens: store.AttemptUsageField{Value: aggregateTestInt64Pointer(math.MaxInt64)}}},
		{RunID: "run", InstanceID: "instance", AttemptID: "attempt-2", Source: store.AttemptSource{Kind: store.AttemptWorkCurrent}, Usage: store.AttemptUsage{InputTokens: store.AttemptUsageField{Value: aggregateTestInt64Pointer(1)}}},
	}

	// When
	summary := BuildWithAttempts(store.Run{}, nil, nil, attempts)

	// Then
	if summary.AllAttempts.InputTokens.Value == nil || *summary.AllAttempts.InputTokens.Value != math.MaxInt64 {
		t.Fatalf("all-attempt total overflowed: %+v", summary.AllAttempts.InputTokens)
	}
}

func TestBuildWithAttempts_deduplicates_identical_full_attempt_identity(t *testing.T) {
	// Given
	record := store.AttemptRecord{
		RunID:         "run",
		InstanceID:    "instance",
		AttemptID:     "attempt",
		Source:        store.AttemptSource{Kind: store.AttemptWorkCurrent},
		Usage:         store.AttemptUsage{InputTokens: store.AttemptUsageField{Value: aggregateTestInt64Pointer(5)}},
		ResolvedImage: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}

	// When
	summary := BuildWithAttempts(store.Run{}, nil, nil, []store.AttemptRecord{record, record})

	// Then
	if summary.AllAttempts.CurrentAttempts != 1 || summary.AllAttempts.InputTokens.Value == nil || *summary.AllAttempts.InputTokens.Value != 5 {
		t.Fatalf("identical attempt was billed more than once: %+v", summary.AllAttempts)
	}
}

func TestBuildWithAttempts_deduplicates_identical_carried_attempt_identity(t *testing.T) {
	// Given
	record := store.AttemptRecord{
		RunID:      "target-run",
		InstanceID: "target-instance",
		AttemptID:  "attempt",
		Source: store.AttemptSource{
			Kind:       store.AttemptWorkCarried,
			RunID:      "source-run",
			InstanceID: "source-instance",
			AttemptID:  "attempt",
		},
	}

	// When
	summary := BuildWithAttempts(store.Run{}, nil, nil, []store.AttemptRecord{record, record})

	// Then
	if summary.AllAttempts.CarriedAttempts != 1 || summary.AllAttempts.CurrentAttempts != 0 {
		t.Fatalf("identical carried attempt was counted more than once: %+v", summary.AllAttempts)
	}
}

func TestBuildWithAttempts_keeps_same_attempt_id_from_distinct_full_identities(t *testing.T) {
	// Given
	first := store.AttemptRecord{RunID: "run-a", InstanceID: "instance", AttemptID: "attempt", Source: store.AttemptSource{Kind: store.AttemptWorkCurrent}}
	second := store.AttemptRecord{RunID: "run-b", InstanceID: "instance", AttemptID: "attempt", Source: store.AttemptSource{Kind: store.AttemptWorkCurrent}}

	// When
	summary := BuildWithAttempts(store.Run{}, nil, nil, []store.AttemptRecord{first, second})

	// Then
	if summary.AllAttempts.CurrentAttempts != 2 {
		t.Fatalf("distinct full attempt identities were collapsed: %+v", summary.AllAttempts)
	}
}

func TestBuildWithAttemptsChecked_rejects_conflicting_duplicate_identity(t *testing.T) {
	// Given
	first := store.AttemptRecord{RunID: "run", InstanceID: "instance", AttemptID: "attempt", Source: store.AttemptSource{Kind: store.AttemptWorkCurrent}, Usage: store.AttemptUsage{InputTokens: store.AttemptUsageField{Value: aggregateTestInt64Pointer(5)}}}
	second := first
	second.Usage.InputTokens.Value = aggregateTestInt64Pointer(9)

	// When
	summary, err := BuildWithAttemptsChecked(store.Run{}, nil, nil, []store.AttemptRecord{first, second})

	// Then
	var conflict *AttemptIdentityConflictError
	if !errors.As(err, &conflict) || conflict.RunID != "run" || conflict.InstanceID != "instance" || conflict.AttemptID != "attempt" {
		t.Fatalf("conflicting identity was not returned as a typed error: %T %v", err, err)
	}
	if summary.AllAttempts.CurrentAttempts != 0 || summary.AllAttempts.InputTokens.Value != nil || len(summary.AllAttempts.Conflicts) != 1 {
		t.Fatalf("conflicting attempt was silently billed: %+v", summary.AllAttempts)
	}
}

func TestBuildWithAttempts_legacy_API_surfaces_conflict_without_billing_it(t *testing.T) {
	// Given
	first := store.AttemptRecord{RunID: "run", InstanceID: "instance", AttemptID: "attempt", Source: store.AttemptSource{Kind: store.AttemptWorkCurrent}, Usage: store.AttemptUsage{InputTokens: store.AttemptUsageField{Value: aggregateTestInt64Pointer(5)}}}
	second := first
	second.Usage.InputTokens.Value = aggregateTestInt64Pointer(9)

	// When
	summary := BuildWithAttempts(store.Run{}, nil, nil, []store.AttemptRecord{first, second})

	// Then
	if summary.AllAttempts.CurrentAttempts != 0 || summary.AllAttempts.InputTokens.Value != nil || summary.AllAttempts.Coverage != AttemptCoveragePartial || len(summary.AllAttempts.Conflicts) != 1 {
		t.Fatalf("legacy aggregate hid or billed conflicting attempt identity: %+v", summary.AllAttempts)
	}
}

func aggregateTestInt64Pointer(value int64) *int64 {
	return &value
}
