package localrunner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
	"dawn.local/dawn/runner/runner-local/runfs"
)

type legacySchemaStore struct {
	store.RunStore
}

func (s legacySchemaStore) FinalizeAttempt(ctx context.Context, input store.FinalizeInput, at time.Time) error {
	input.Result.Termination = nil
	input.Result.ResolvedProviderModel = nil
	input.Result.ResolvedProviderModelSource = ""
	input.Result.ResolvedContainerPlatform = ""
	input.Result.UsageSources = usage.FieldSources{}
	if input.Result.Usage != nil {
		input.Result.Usage.CachedInputTokens = nil
	}
	return s.RunStore.FinalizeAttempt(ctx, input, at)
}

func TestProgressStore_does_not_requeue_before_attempt_record_is_durable(t *testing.T) {
	// Given
	runStore := store.NewMemoryStore()
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.RetryCount = 1
	_, err := runStore.CreateRun(context.Background(), store.CreateRunInput{
		RunID:         "run_persistence",
		ProjectID:     "project",
		CreatedByUser: "user",
		SourceKind:    runbundle.SourceKindLocalFiles,
		Bundle:        bundle,
		At:            time.Unix(10, 0).UTC(),
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	claim, ok, err := runStore.ClaimPendingInstance(context.Background(), "worker", time.Minute, time.Unix(20, 0).UTC())
	if err != nil || !ok {
		t.Fatalf("claim attempt: ok=%t err=%v", ok, err)
	}
	runDir := filepath.Join(t.TempDir(), "run")
	conflictPath := runfs.AttemptResultPath(runDir, claim.Instance.InstanceID, claim.AttemptID)
	if err := os.MkdirAll(filepath.Dir(conflictPath), 0o755); err != nil {
		t.Fatalf("create attempt dir: %v", err)
	}
	if err := os.WriteFile(conflictPath, []byte("conflicting record"), 0o600); err != nil {
		t.Fatalf("write conflict: %v", err)
	}
	progress := newProgressStore(runStore, func(string) (string, error) { return runDir, nil }, nil)

	// When
	retried, err := progress.RequeueInfraFailure(context.Background(), store.RequeueInfraFailureInput{
		AttemptID:     claim.AttemptID,
		RunID:         claim.Run.RunID,
		InstanceID:    claim.Instance.InstanceID,
		Result:        store.InstanceResult{FinalState: domain.InstanceStateInfraFailed},
		MaxRetryCount: 1,
	}, time.Unix(30, 0).UTC())

	// Then
	var conflict *AttemptRecordConflictError
	if retried || !errors.As(err, &conflict) {
		t.Fatalf("expected durable-record conflict before retry, retried=%t err=%T %v", retried, err, err)
	}
	instance, err := runStore.GetInstance(context.Background(), claim.Instance.InstanceID)
	if err != nil {
		t.Fatalf("get instance: %v", err)
	}
	if instance.State != domain.InstanceStateProvisioning {
		t.Fatalf("instance requeued without durable attempt record: %s", instance.State)
	}
}

func TestService_file_ledger_restores_attempt_metadata_dropped_by_legacy_store_schema(t *testing.T) {
	// Given
	runDir := testRunDir(t.TempDir(), "legacy-schema")
	baseStore := store.NewMemoryStore()
	model := "provider/resolved"
	cached := int64(20)
	executor := &attemptScriptExecutor{results: []store.InstanceResult{{
		FinalState:                  domain.InstanceStateSucceeded,
		Usage:                       &usage.Metrics{InputTokens: int64Ptr(50), CachedInputTokens: &cached},
		UsageSources:                usage.FieldSources{InputTokens: usage.SourceTrajectory, CachedInputTokens: usage.SourceFinalTelemetry},
		Termination:                 &store.AgentTermination{Kind: store.AgentTerminationDeadline, StopEnforced: true},
		ResolvedProviderModel:       &model,
		ResolvedProviderModelSource: store.ProviderModelSourceResponse,
		ResolvedContainerPlatform:   "linux/arm64",
	}}}
	service, err := NewService(Config{RunStore: legacySchemaStore{RunStore: baseStore}, Executor: executor, EngineConfig: defaultEngineConfig()})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("run_legacy_schema", "legacy", validBundle(), runDir))
	if err != nil {
		t.Fatalf("submit run: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	service.Start(ctx)
	defer shutdownAttemptTestService(service)

	// When
	if _, err := service.WaitForTerminalRun(ctx, run.RunID, 5*time.Millisecond); err != nil {
		t.Fatalf("wait for run: %v", err)
	}

	// Then
	body, err := os.ReadFile(runfs.InstanceResultPath(runDir, run.RunID+"-inst-0001"))
	if err != nil {
		t.Fatalf("read latest result: %v", err)
	}
	var latest struct {
		Termination               *store.AgentTermination `json:"termination"`
		ResolvedProviderModel     *string                 `json:"resolved_provider_model"`
		ResolvedContainerPlatform string                  `json:"resolved_container_platform"`
		Usage                     *usage.Metrics          `json:"usage"`
	}
	if err := json.Unmarshal(body, &latest); err != nil {
		t.Fatalf("decode latest result: %v", err)
	}
	if latest.Termination == nil || latest.ResolvedProviderModel == nil || *latest.ResolvedProviderModel != model || latest.ResolvedContainerPlatform != "linux/arm64" || latest.Usage == nil || latest.Usage.CachedInputTokens == nil || *latest.Usage.CachedInputTokens != cached {
		t.Fatalf("file-ledger overlay missing: %+v", latest)
	}
}

func TestLoadInstanceAttemptRecords_rejects_symlinked_attempt_record(t *testing.T) {
	// Given
	runDir := t.TempDir()
	attemptPath := runfs.AttemptResultPath(runDir, "instance", "attempt")
	if err := os.MkdirAll(filepath.Dir(attemptPath), 0o755); err != nil {
		t.Fatalf("create attempt dir: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "attempt.json")
	startedAt := time.Unix(10, 0).UTC()
	body, err := json.Marshal(store.AttemptRecord{
		SchemaVersion: store.AttemptRecordSchemaVersion,
		RunID:         "run",
		InstanceID:    "instance",
		AttemptID:     "attempt",
		Source:        store.AttemptSource{Kind: store.AttemptWorkCurrent},
		StartedAt:     startedAt,
		EndedAt:       startedAt.Add(time.Second),
		Result:        store.InstanceResult{FinalState: domain.InstanceStateSucceeded},
	})
	if err != nil {
		t.Fatalf("marshal outside record: %v", err)
	}
	if err := os.WriteFile(outside, body, 0o600); err != nil {
		t.Fatalf("write outside record: %v", err)
	}
	if err := os.Symlink(outside, attemptPath); err != nil {
		t.Fatalf("symlink attempt record: %v", err)
	}

	// When
	_, err = loadInstanceAttemptRecords(runDir, "run", "instance")

	// Then
	var readErr *AttemptRecordReadError
	if !errors.As(err, &readErr) || readErr.Kind != AttemptRecordReadInvalid {
		t.Fatalf("symlinked attempt record accepted: %T %v", err, err)
	}
}

func TestWriteJSONAtomic_allows_concurrent_terminal_snapshot_writers(t *testing.T) {
	// Given
	path := filepath.Join(t.TempDir(), "artifacts.json")
	start := make(chan struct{})
	errorsFound := make(chan error, 32)
	var writers sync.WaitGroup
	for index := range 32 {
		writers.Add(1)
		go func() {
			defer writers.Done()
			<-start
			errorsFound <- writeJSONAtomic(path, map[string]int{"writer": index})
		}()
	}

	// When
	close(start)
	writers.Wait()
	close(errorsFound)

	// Then
	for err := range errorsFound {
		if err != nil {
			t.Fatalf("concurrent atomic writer failed: %v", err)
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read final snapshot: %v", err)
	}
	var payload map[string]int
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("final snapshot is incomplete: %v", err)
	}
}
