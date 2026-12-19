package runhistory

import "dawn.local/dawn/runner/runner-core/store"

func projectAttemptRecord(record store.AttemptRecord) AttemptRecordSummary {
	result := AttemptRecordSummary{
		RunID: record.RunID, InstanceID: record.InstanceID, AttemptID: record.AttemptID,
		Kind: string(record.Source.Kind), StartedAt: record.StartedAt.UTC(), EndedAt: record.EndedAt.UTC(),
		FinalState: record.Result.FinalState, ResolvedProviderModel: cloneString(record.ResolvedProviderModel),
		ActualPlatform: stringPointer(string(record.ResolvedContainerPlatform)),
		Usage: AttemptUsageValues{
			InputTokens: cloneInt64(record.Usage.InputTokens.Value), OutputTokens: cloneInt64(record.Usage.OutputTokens.Value),
			CachedInputTokens: cloneInt64(record.Usage.CachedInputTokens.Value), TotalTokens: cloneInt64(record.Usage.TotalTokens.Value),
			ToolCalls: cloneInt64(record.Usage.ToolCalls.Value), ReasoningOutputTokens: cloneInt64(record.Usage.ReasoningOutputTokens.Value),
		},
		Timing: AttemptTimingValues{
			ProvisioningMS: cloneInt64(record.Timing.Provisioning.DurationMS), AgentMS: cloneInt64(record.Timing.Agent.DurationMS),
			GraderMS: cloneInt64(record.Timing.Grader.DurationMS),
		},
		Termination: projectTermination(record.Termination),
	}
	if record.Source.Kind == store.AttemptWorkCarried {
		result.Source = &AttemptSourceReference{RunID: record.Source.RunID, InstanceID: record.Source.InstanceID, AttemptID: record.Source.AttemptID}
	}
	return result
}

func projectTermination(termination *store.AgentTermination) *TerminationSummary {
	if termination == nil {
		return nil
	}
	result := &TerminationSummary{
		Kind: string(termination.Kind), LimitField: string(termination.LimitField),
		Limit: cloneInt64(termination.Limit), Observed: cloneInt64(termination.Observed), Overshoot: cloneInt64(termination.Overshoot),
		DeadlineSeconds: cloneInt64(termination.DeadlineSeconds), AgentElapsedMS: cloneInt64(termination.AgentElapsedMS),
		StopEnforced: termination.StopEnforced,
	}
	if !termination.ObservedAt.IsZero() {
		result.ObservedAt = cloneTime(&termination.ObservedAt)
	}
	return result
}
