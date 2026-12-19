package localrunner

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-local/runfs"
)

type shutdownExecutor struct{ started, cleaning, release chan struct{} }

func (e shutdownExecutor) ExecuteInstance(ctx context.Context, _ store.Run, _ store.Instance, _ func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	close(e.started)
	<-ctx.Done()
	close(e.cleaning)
	<-e.release
	return store.InstanceResult{}, nil, ctx.Err()
}

func TestShutdownCancelsPendingAndPersistsAfterWorkerCleanup(t *testing.T) {
	// Given
	executor := shutdownExecutor{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	runStore := store.NewMemoryStore()
	service, err := NewService(Config{RunStore: runStore, Executor: executor, EngineConfig: engine.Config{WorkerCount: 1, ReaperInterval: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	lifecycle, ok := service.(Lifecycle)
	if !ok {
		t.Fatal("local service has no shutdown lifecycle")
	}
	runDir := testRunDir(t.TempDir(), "shutdown")
	run, err := service.SubmitRun(context.Background(), freshSubmitInput("shutdown", "cancel", validBundleWithCases("active", "pending"), runDir))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	service.Start(ctx)
	select {
	case <-executor.started:
	case <-ctx.Done():
		t.Fatal("executor did not start")
	}
	finished := make(chan error, 1)
	// When
	go func() { finished <- lifecycle.Shutdown(ctx) }()
	select {
	case <-executor.cleaning:
	case err := <-finished:
		t.Fatalf("shutdown returned before cleanup: %v", err)
	case <-ctx.Done():
		t.Fatal("shutdown did not cancel executor")
	}
	instances, err := runStore.ListInstances(ctx, run.RunID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(instances) != 2 || instances[1].State != domain.InstanceStateCanceled {
		t.Fatal("pending instance was not canceled before joining")
	}
	close(executor.release)
	// Then
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("shutdown did not join")
	}
	progress, err := LoadProgressSnapshot(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(progress.Completed) != 2 {
		t.Fatal("terminal progress omits canceled instances")
	}
	for _, instance := range progress.Completed {
		if instance.Result.FinalState != domain.InstanceStateCanceled {
			t.Fatal("canceled result changed semantics")
		}
	}
	body, err := os.ReadFile(runfs.ResultsPath(runDir))
	if err != nil {
		t.Fatal(err)
	}
	var results struct {
		State domain.RunState `json:"state"`
	}
	if err := json.Unmarshal(body, &results); err != nil {
		t.Fatal(err)
	}
	if results.State != domain.RunStateCanceled {
		t.Fatalf("persisted result state: %s", results.State)
	}
	if info, err := os.Stat(runfs.EventsPath(runDir)); err != nil || info.Size() == 0 {
		t.Fatal("terminal events were not persisted")
	}
}
