package localrunner

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"dawn.local/dawn/runner/runner-core/store"
)

// Lifecycle is the optional in-process shutdown contract. Remote services and
// runnerapi.Service implementations do not need to own a local worker pool.
type Lifecycle interface {
	CancelRun(context.Context, string) (store.Run, error)
	Shutdown(context.Context) error
}

type serviceLifecycle struct {
	mu                sync.Mutex
	started, stopping bool
	cancel            context.CancelFunc
}

func (s *Service) Start(ctx context.Context) {
	s.lifecycle.mu.Lock()
	defer s.lifecycle.mu.Unlock()
	if s.lifecycle.started || s.lifecycle.stopping {
		return
	}
	s.lifecycle.started = true
	workerCtx, cancel := context.WithCancel(ctx)
	s.lifecycle.cancel = cancel
	if s.pruneCoordinator != nil {
		s.pruneCoordinator.Start(workerCtx)
	}
	s.pool.Start(workerCtx)
}

func (s *Service) CancelRun(ctx context.Context, runID string) (store.Run, error) {
	run, err := s.runStore.GetRun(ctx, runID, false)
	if err != nil {
		return store.Run{}, err
	}
	if run.State.IsTerminal() {
		return run, nil
	}
	if _, err := s.runStore.CancelRun(ctx, runID, "USER_REQUEST", "local session ended", s.now()); err != nil {
		return store.Run{}, err
	}
	if _, err := s.runStore.SweepCancelingRuns(ctx, s.now()); err != nil {
		return store.Run{}, err
	}
	if err := s.progress.syncRunProgress(ctx, runID); err != nil {
		return store.Run{}, err
	}
	if err := s.ensureTerminalRunSnapshot(ctx, runID); err != nil {
		return store.Run{}, err
	}
	return s.runStore.GetRun(ctx, runID, false)
}

// Shutdown requests cancellation before stopping workers, joins all owned
// goroutines, then persists snapshots after the final executor cleanup returns.
func (s *Service) Shutdown(ctx context.Context) error {
	s.lifecycle.mu.Lock()
	s.lifecycle.stopping = true
	cancel := s.lifecycle.cancel
	s.lifecycle.mu.Unlock()
	s.mu.RLock()
	runIDs := make([]string, 0, len(s.runDirs))
	for runID := range s.runDirs {
		runIDs = append(runIDs, runID)
	}
	s.mu.RUnlock()
	var failures []error
	for _, runID := range runIDs {
		if _, err := s.CancelRun(ctx, runID); err != nil {
			failures = append(failures, fmt.Errorf("cancel run %s: %w", runID, err))
		}
	}
	if cancel != nil {
		cancel()
	}
	if err := s.pool.Wait(ctx); err != nil {
		return errors.Join(append(failures, fmt.Errorf("wait for executor cleanup: %w", err))...)
	}
	if s.pruneCoordinator != nil {
		if err := s.pruneCoordinator.Wait(ctx); err != nil {
			return errors.Join(append(failures, fmt.Errorf("wait for image maintenance: %w", err))...)
		}
	}
	for _, runID := range runIDs {
		if err := s.progress.syncRunProgress(ctx, runID); err != nil {
			failures = append(failures, fmt.Errorf("persist run progress: %w", err))
		}
		if err := s.ensureTerminalRunSnapshot(ctx, runID); err != nil {
			failures = append(failures, fmt.Errorf("persist final run snapshot: %w", err))
		}
	}
	return errors.Join(failures...)
}
