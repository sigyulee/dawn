package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
)

type gatedCleanupExecutor struct {
	started  chan struct{}
	cleaning chan struct{}
	release  chan struct{}
}

func (e gatedCleanupExecutor) ExecuteInstance(ctx context.Context, _ store.Run, _ store.Instance, _ func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	close(e.started)
	<-ctx.Done()
	close(e.cleaning)
	<-e.release
	return store.InstanceResult{}, nil, ctx.Err()
}

func TestPoolWaitJoinsExecutorCleanupAndFinalization(t *testing.T) {
	// Given
	runStore := store.NewMemoryStore()
	_, err := runStore.CreateRun(context.Background(), store.CreateRunInput{RunID: "joined", ProjectID: "project", CreatedByUser: "local", Bundle: testBundle(), At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	executor := gatedCleanupExecutor{make(chan struct{}), make(chan struct{}), make(chan struct{})}
	pool := NewPool(runStore, executor, Config{WorkerCount: 1})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pool.Start(ctx)
	select {
	case <-executor.started:
	case <-ctx.Done():
		t.Fatal("executor did not start")
	}
	cancel()
	select {
	case <-executor.cleaning:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not enter cleanup")
	}
	waitCtx, stopWait := context.WithCancel(context.Background())
	stopWait()
	// When
	err = pool.Wait(waitCtx)
	// Then
	if !errors.Is(err, context.Canceled) {
		close(executor.release)
		t.Fatalf("pool returned before cleanup: %v", err)
	}
	close(executor.release)
	joinCtx, stopJoin := context.WithTimeout(context.Background(), 3*time.Second)
	defer stopJoin()
	if err := pool.Wait(joinCtx); err != nil {
		t.Fatal(err)
	}
	instances, err := runStore.ListInstances(joinCtx, "joined", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(instances) != 1 || instances[0].State != domain.InstanceStateCanceled {
		t.Fatal("Wait returned before terminal instance finalization")
	}
}
