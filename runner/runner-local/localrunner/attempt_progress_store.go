package localrunner

import (
	"context"
	"fmt"
	"strings"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-local/runfs"
)

func (p *progressStore) BeginExecutionAttempt(ctx context.Context, claim store.ClaimedWork) error {
	return p.syncAttemptLive(ctx, claim.Run.RunID, claim.Instance.InstanceID, claim.AttemptID, claim.AttemptStartedAt)
}

func (p *progressStore) UpdateInstanceState(ctx context.Context, runID, instanceID, attemptID string, state domain.InstanceState, at time.Time) error {
	if err := p.RunStore.UpdateInstanceState(ctx, runID, instanceID, attemptID, state, at); err != nil {
		return err
	}
	if err := p.syncAttemptLive(context.Background(), runID, instanceID, attemptID, at); err != nil {
		return fmt.Errorf("persist live attempt state: %w", err)
	}
	return nil
}

func (p *progressStore) UpdateInstanceImage(ctx context.Context, runID, instanceID, attemptID, image string, at time.Time) error {
	if err := p.RunStore.UpdateInstanceImage(ctx, runID, instanceID, attemptID, image, at); err != nil {
		return err
	}
	if err := p.syncAttemptLive(context.Background(), runID, instanceID, attemptID, at); err != nil {
		return fmt.Errorf("persist live attempt image: %w", err)
	}
	return nil
}

func (p *progressStore) syncAttemptLive(ctx context.Context, runID, instanceID, attemptID string, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	attempt, err := findAttempt(ctx, p.RunStore, instanceID, attemptID)
	if err != nil {
		return err
	}
	instance, err := p.RunStore.GetInstance(ctx, instanceID)
	if err != nil {
		return err
	}
	runDir, err := p.runDir(runID)
	if err != nil {
		return err
	}
	return writeJSONAtomic(runfs.AttemptLivePath(runDir, instanceID, attemptID), store.AttemptLiveRecord{
		SchemaVersion: store.AttemptRecordSchemaVersion,
		RunID:         runID,
		InstanceID:    instanceID,
		AttemptID:     attemptID,
		StartedAt:     attempt.CreatedAt,
		UpdatedAt:     at,
		State:         instance.State,
		ResolvedImage: strings.TrimSpace(instance.Case.Image),
	})
}

func (p *progressStore) FinalizeAttempt(ctx context.Context, in store.FinalizeInput, at time.Time) error {
	if err := p.persistTerminalAttempt(context.Background(), in.RunID, in.InstanceID, in.AttemptID, in.Result, in.Artifacts, at, store.AttemptSource{Kind: store.AttemptWorkCurrent}); err != nil {
		return fmt.Errorf("persist finalized attempt: %w", err)
	}
	if err := p.RunStore.FinalizeAttempt(ctx, in, at); err != nil {
		return err
	}
	if err := p.syncRunProgress(context.Background(), in.RunID); err != nil {
		return err
	}
	return p.maybePersistTerminalSnapshot(context.Background(), in.RunID)
}

func (p *progressStore) RequeueInfraFailure(ctx context.Context, in store.RequeueInfraFailureInput, at time.Time) (bool, error) {
	shouldRetry, err := p.retryAvailable(ctx, in)
	if err != nil {
		return false, err
	}
	if shouldRetry {
		if err := p.persistTerminalAttempt(context.Background(), in.RunID, in.InstanceID, in.AttemptID, in.Result, in.Artifacts, at, store.AttemptSource{Kind: store.AttemptWorkCurrent}); err != nil {
			return false, fmt.Errorf("persist retried attempt: %w", err)
		}
	}
	return p.RunStore.RequeueInfraFailure(ctx, in, at)
}

func (p *progressStore) retryAvailable(ctx context.Context, in store.RequeueInfraFailureInput) (bool, error) {
	if !in.Result.FinalState.IsInfraFailure() || in.MaxRetryCount <= 0 {
		return false, nil
	}
	events, err := p.RunStore.ListInstanceEvents(ctx, in.InstanceID)
	if err != nil {
		return false, err
	}
	usedRetries := 0
	for _, event := range events {
		if event.Source == "retry" {
			usedRetries++
		}
	}
	return usedRetries < in.MaxRetryCount, nil
}
