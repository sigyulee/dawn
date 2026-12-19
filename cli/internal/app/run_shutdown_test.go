package app

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dawn.local/dawn/cli/internal/missioncontrol"
	"dawn.local/dawn/cli/internal/plaincontrol"
	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-local/localexecutor"
	"dawn.local/dawn/runner/runner-local/localrunner"
)

type appCleanupExecutor struct {
	started, cleaning, release chan struct{}
	cleaned                    atomic.Bool
}

func (e *appCleanupExecutor) ExecuteInstance(ctx context.Context, _ store.Run, _ store.Instance, _ func(domain.InstanceState) error, _ func(string) error) (store.InstanceResult, []store.Artifact, error) {
	close(e.started)
	<-ctx.Done()
	close(e.cleaning)
	<-e.release
	e.cleaned.Store(true)
	return store.InstanceResult{}, nil, ctx.Err()
}

type observedLifecycleService struct {
	runnerapi.Service
	localrunner.Lifecycle
	entered chan struct{}
}

func (s observedLifecycleService) Shutdown(ctx context.Context) error {
	close(s.entered)
	return s.Lifecycle.Shutdown(ctx)
}

func TestLocalRunJoinsRealServiceOnEveryMonitorExit(t *testing.T) {
	for _, scenario := range []string{"abort", "monitor-error", "parent-cancel", "monitor-timeout", "plain-abort"} {
		t.Run(scenario, func(t *testing.T) {
			// Given
			originalExecutor, originalService := newLocalExecutor, newLocalRunnerService
			originalTUI, originalPlain := launchMissionControl, launchPlainControl
			testCtx, testCancel := context.WithTimeout(context.Background(), 4*time.Second)
			runCtx, parentCancel := context.WithCancel(testCtx)
			executor := &appCleanupExecutor{started: make(chan struct{}), cleaning: make(chan struct{}), release: make(chan struct{})}
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(executor.release) }) }
			shutdownEntered := make(chan struct{})
			returned := make(chan error, 1)
			t.Cleanup(func() {
				parentCancel()
				release()
				testCancel()
				newLocalExecutor, newLocalRunnerService = originalExecutor, originalService
				launchMissionControl, launchPlainControl = originalTUI, originalPlain
			})
			newLocalExecutor = func(localexecutor.Config) (engine.Executor, error) { return executor, nil }
			newLocalRunnerService = func(cfg localrunner.Config) (runnerapi.Service, error) {
				cfg.EngineConfig.ReaperInterval = time.Hour
				service, err := localrunner.NewService(cfg)
				if err != nil {
					return nil, err
				}
				lifecycle, ok := service.(localrunner.Lifecycle)
				if !ok {
					return nil, errors.New("real local service lacks lifecycle")
				}
				return observedLifecycleService{service, lifecycle, shutdownEntered}, nil
			}
			monitor := func(ctx context.Context) (missioncontrol.Outcome, error) {
				select {
				case <-executor.started:
				case <-testCtx.Done():
					return missioncontrol.Outcome{}, testCtx.Err()
				}
				switch scenario {
				case "monitor-error":
					return missioncontrol.Outcome{}, errors.New("monitor disconnected")
				case "parent-cancel":
					parentCancel()
					return missioncontrol.Outcome{}, ctx.Err()
				case "monitor-timeout":
					<-ctx.Done()
					return missioncontrol.Outcome{}, ctx.Err()
				default:
					return missioncontrol.Outcome{Aborted: true}, nil
				}
			}
			launchMissionControl = func(ctx context.Context, _ missioncontrol.Config) (missioncontrol.Outcome, error) {
				return monitor(ctx)
			}
			launchPlainControl = func(ctx context.Context, _ plaincontrol.Config) (missioncontrol.Outcome, error) { return monitor(ctx) }
			bundle := validRemoteSuiteRunBundle(t)
			bundle.ResolvedSnapshot.Execution.InstanceTimeoutSecond = 60
			bundle.ResolvedSnapshot.Execution.SamplesPerCase = 2
			bundle.ResolvedSnapshot.Instances = runbundle.BuildInstanceSpecs(bundle.ResolvedSnapshot.Cases, 2)
			runDir := filepath.Join(t.TempDir(), "output")
			request := localRunRequest{Submit: runnerapi.SubmitInput{RunID: "shutdown", OutputDir: runDir, ProjectID: "local", CreatedByUser: "local", Bundle: bundle}, NonInteractive: scenario == "plain-abort"}
			if scenario == "monitor-timeout" {
				request.Timeout = 5 * time.Millisecond
			}
			a := New(&bytes.Buffer{}, &bytes.Buffer{})
			// When
			go func() { returned <- a.executeLocalRun(runCtx, request) }()
			select {
			case <-shutdownEntered:
			case err := <-returned:
				t.Fatalf("CLI returned without joining service: %v", err)
			case <-testCtx.Done():
				t.Fatal("CLI never requested shutdown")
			}
			select {
			case <-executor.cleaning:
			case err := <-returned:
				t.Fatalf("CLI returned before executor cleanup: %v", err)
			case <-testCtx.Done():
				t.Fatal("shutdown never canceled executor")
			}
			release()
			// Then
			select {
			case err := <-returned:
				if err == nil {
					t.Fatal("aborted monitor unexpectedly succeeded")
				}
			case <-testCtx.Done():
				t.Fatal("CLI never returned after cleanup")
			}
			if !executor.cleaned.Load() {
				t.Fatal("CLI returned before actual executor cleanup")
			}
			progress, err := localrunner.LoadProgressSnapshot(runDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(progress.Completed) != 2 {
				t.Fatal("CLI returned with incomplete persisted progress")
			}
			for _, instance := range progress.Completed {
				if instance.Result.FinalState != domain.InstanceStateCanceled {
					t.Fatalf("cancellation changed semantics: %s", instance.Result.FinalState)
				}
			}
		})
	}
}
