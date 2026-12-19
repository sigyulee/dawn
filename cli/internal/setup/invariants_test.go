package setup

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func TestNewPreparationSupersedesOlderConcurrentWork(t *testing.T) {
	// Given
	session, draft := testSession(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	session.config.PrepareImages = func(ctx context.Context, _ localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		if calls.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return cases, nil
	}
	first := make(chan error, 1)
	go func() { _, err := session.Prepare(ctx, draft.Basics, nil); first <- err }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first preparation did not begin")
	}
	// When
	latest, err := session.Prepare(ctx, draft.Basics, nil)
	close(release)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if err == nil {
			t.Fatal("superseded preparation published")
		}
	case <-ctx.Done():
		t.Fatal("old preparation did not finish")
	}
	if len(session.prepared) != 1 {
		t.Fatal("preparation history grew beyond latest result")
	}
	if _, ok := session.prepared[latest.ID]; !ok {
		t.Fatal("latest preparation was overwritten")
	}
}

func TestReturnedRunCannotMutateStoredPreparation(t *testing.T) {
	// Given
	session, draft := testSession(t)
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := wizard.Result{Draft: draft, Prepared: prepared}
	first, err := session.Build(context.Background(), result)
	if err != nil {
		t.Fatal(err)
	}
	first.Bundle.ResolvedSnapshot.Cases[0].TestCommand[0] = "changed"
	first.Executor.Env["OPENAI_API_KEY"] = "changed"
	*first.PreparationTimings.SourceMilliseconds = 999999
	// When
	second, err := session.Build(context.Background(), result)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if second.Bundle.ResolvedSnapshot.Cases[0].TestCommand[0] != "bash" || second.Executor.Env["OPENAI_API_KEY"] != "test-selected-key" || *second.PreparationTimings.SourceMilliseconds == 999999 {
		t.Fatal("returned run mutated stored preparation")
	}
}

func TestRuntimeRejectsExcessiveValuesBeforeCompilation(t *testing.T) {
	for _, field := range []string{"samples", "timeout"} {
		t.Run(field, func(t *testing.T) {
			// Given
			draft := wizard.Draft{Model: "custom", Effort: "high", Samples: 1, TimeoutSeconds: 1800, ExecutionMode: "full"}
			if field == "samples" {
				draft.Samples = 1_000_001
			} else {
				draft.TimeoutSeconds = int(^uint(0) >> 1)
			}
			// When
			err := validateRuntime(draft, 2)
			// Then
			if err == nil || !strings.Contains(err.Error(), field) {
				t.Fatalf("invalid %s was not rejected", field)
			}
		})
	}
}
