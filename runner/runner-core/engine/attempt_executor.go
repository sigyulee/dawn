package engine

import (
	"context"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
)

// AttemptExecution identifies one immutable claimed execution. Executors that
// need attempt-scoped persistence implement AttemptExecutor; legacy executors
// continue through Executor without synthesizing an identity.
type AttemptExecution struct {
	AttemptID string
	StartedAt time.Time
}

type AttemptExecutor interface {
	ExecuteAttempt(
		ctx context.Context,
		run store.Run,
		inst store.Instance,
		attempt AttemptExecution,
		updateState func(domain.InstanceState) error,
		updateResolvedImage func(string) error,
	) (store.InstanceResult, []store.Artifact, error)
}

func executeClaim(
	ctx context.Context,
	executor Executor,
	claim store.ClaimedWork,
	updateState func(domain.InstanceState) error,
	updateResolvedImage func(string) error,
) (store.InstanceResult, []store.Artifact, error) {
	if attemptExecutor, ok := executor.(AttemptExecutor); ok {
		return attemptExecutor.ExecuteAttempt(ctx, claim.Run, claim.Instance, AttemptExecution{
			AttemptID: claim.AttemptID,
			StartedAt: claim.AttemptStartedAt,
		}, updateState, updateResolvedImage)
	}
	return executor.ExecuteInstance(ctx, claim.Run, claim.Instance, updateState, updateResolvedImage)
}
