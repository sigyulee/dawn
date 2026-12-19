package agentexecutor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/telemetry"
	"dawn.local/dawn/runner/runner-core/usage"
)

type TelemetryPersistenceError struct {
	Err error
}

func (e *TelemetryPersistenceError) Error() string {
	return fmt.Sprintf("persist budget telemetry observation: %v", e.Err)
}

func (e *TelemetryPersistenceError) Unwrap() error {
	return e.Err
}

func (e *Executor) waitForExitWithBudget(ctx context.Context, runID string, startedAt, attemptStartedAt time.Time, budget runbundle.AgentBudget) (int, string, *store.AgentTermination, error) {
	waitCtx := ctx
	cancel := func() {}
	if budget.DeadlineSeconds > 0 {
		waitCtx, cancel = context.WithDeadline(ctx, startedAt.Add(time.Duration(budget.DeadlineSeconds)*time.Second))
	}
	defer cancel()
	ticker := time.NewTicker(e.pollInterval)
	defer ticker.Stop()

	for {
		status, err := e.getRun(waitCtx)
		if err != nil {
			if errors.Is(waitCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return 0, "", deadlineTermination(startedAt, budget.DeadlineSeconds, time.Now().UTC()), nil
			}
			return 0, "", nil, err
		}
		if status.State == "exited" {
			exitCode := 0
			if status.ExitCode != nil {
				exitCode = *status.ExitCode
			}
			return exitCode, status.TrajectoryStatus, nil, nil
		}
		if snapshot, telemetryErr := e.fetchTelemetry(waitCtx, runID); telemetryErr == nil {
			snapshot.AttemptStartedAt = attemptStartedAt
			termination := observedTermination(snapshot, budget)
			if persistErr := e.persistTelemetry(snapshot); persistErr != nil {
				return 0, "", termination, &TelemetryPersistenceError{Err: persistErr}
			}
			if termination != nil {
				return 0, "", termination, nil
			}
		}
		select {
		case <-ctx.Done():
			return 0, "", nil, ctx.Err()
		case <-waitCtx.Done():
			if errors.Is(waitCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return 0, "", deadlineTermination(startedAt, budget.DeadlineSeconds, time.Now().UTC()), nil
			}
			return 0, "", nil, waitCtx.Err()
		case <-ticker.C:
		}
	}
}

func observedTermination(snapshot telemetry.Snapshot, budget runbundle.AgentBudget) *store.AgentTermination {
	candidates := []struct {
		field    store.AgentLimitField
		limit    int64
		observed *int64
	}{
		{field: store.AgentLimitInputTokens, limit: budget.ObservedInputTokens, observed: snapshot.Tokens.InputTokens},
		{field: store.AgentLimitOutputTokens, limit: budget.ObservedOutputTokens, observed: snapshot.Tokens.OutputTokens},
		{field: store.AgentLimitTotalTokens, limit: budget.ObservedTotalTokens, observed: observedTotal(snapshot.Tokens)},
	}
	for _, candidate := range candidates {
		if candidate.limit <= 0 || candidate.observed == nil || *candidate.observed < candidate.limit {
			continue
		}
		limit := candidate.limit
		observed := *candidate.observed
		overshoot := observed - limit
		observedAt := snapshot.ObservedAt
		if observedAt.IsZero() {
			observedAt = time.Now().UTC()
		}
		return &store.AgentTermination{
			Kind:       store.AgentTerminationObservedLimit,
			LimitField: candidate.field,
			Limit:      &limit,
			Observed:   &observed,
			Overshoot:  &overshoot,
			ObservedAt: observedAt,
		}
	}
	return nil
}

func observedTotal(tokens telemetry.TokenUsage) *int64 {
	if tokens.InputTokens == nil || tokens.OutputTokens == nil {
		return nil
	}
	if *tokens.InputTokens > math.MaxInt64-*tokens.OutputTokens {
		total := int64(math.MaxInt64)
		return &total
	}
	total := *tokens.InputTokens + *tokens.OutputTokens
	return &total
}

func refreshObservedTermination(termination *store.AgentTermination, metrics *usage.Metrics) {
	if termination == nil || termination.Kind != store.AgentTerminationObservedLimit || metrics == nil || termination.Limit == nil {
		return
	}
	var observed *int64
	switch termination.LimitField {
	case store.AgentLimitInputTokens:
		observed = metrics.InputTokens
	case store.AgentLimitOutputTokens:
		observed = metrics.OutputTokens
	case store.AgentLimitTotalTokens:
		observed = metricsTotal(metrics)
	}
	if observed == nil || (termination.Observed != nil && *observed <= *termination.Observed) {
		return
	}
	value := *observed
	overshoot := value - *termination.Limit
	termination.Observed = &value
	termination.Overshoot = &overshoot
	termination.ObservedAt = time.Now().UTC()
}

func metricsTotal(metrics *usage.Metrics) *int64 {
	if metrics == nil {
		return nil
	}
	return observedTotal(telemetry.TokenUsage{InputTokens: metrics.InputTokens, OutputTokens: metrics.OutputTokens})
}

func deadlineTermination(startedAt time.Time, seconds int, observedAt time.Time) *store.AgentTermination {
	deadlineSeconds := int64(seconds)
	elapsed := observedAt.Sub(startedAt).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	return &store.AgentTermination{
		Kind:            store.AgentTerminationDeadline,
		DeadlineSeconds: &deadlineSeconds,
		AgentElapsedMS:  &elapsed,
		ObservedAt:      observedAt,
	}
}

func refreshDeadlineElapsed(termination *store.AgentTermination, startedAt, endedAt time.Time) {
	if termination == nil || termination.Kind != store.AgentTerminationDeadline {
		return
	}
	elapsed := endedAt.Sub(startedAt).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	termination.AgentElapsedMS = &elapsed
}

func (e *Executor) stopBudgetedRun(termination *store.AgentTermination) error {
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.deleteRun(stopCtx); err != nil {
		return err
	}
	termination.StopEnforced = true
	return nil
}

func (e *Executor) resolvedPersistedUsage(trajectoryUsage *usage.Metrics) (usage.Resolution, error) {
	observations, err := telemetry.ReadObservations(e.artifactRoot)
	if err != nil {
		return usage.Resolution{}, err
	}
	return usage.Resolve(usage.Observations{
		Trajectory:     trajectoryUsage,
		FinalTelemetry: snapshotUsage(observations.Final),
		LiveTelemetry:  snapshotUsage(observations.Live),
	}), nil
}

func snapshotUsage(snapshot *telemetry.Snapshot) *usage.Metrics {
	if snapshot == nil {
		return nil
	}
	return usage.Clone(&usage.Metrics{
		InputTokens:       snapshot.Tokens.InputTokens,
		OutputTokens:      snapshot.Tokens.OutputTokens,
		CachedInputTokens: snapshot.Tokens.CachedInputTokens,
	})
}
