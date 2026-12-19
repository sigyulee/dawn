package runhistory

import (
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-core/usage"
)

type fixtureAttempt struct {
	CaseID         string
	SampleIndex    int
	ID             string
	Kind           store.AttemptWorkKind
	Input          *int64
	Output         *int64
	Cached         *int64
	Total          *int64
	ToolCalls      *int64
	Provisioning   *int64
	Agent          *int64
	Grader         *int64
	ActualPlatform store.ContainerPlatform
	Artifacts      []store.Artifact
}

type fixtureAttemptLocation struct {
	RunDir     string
	RunID      string
	InstanceID string
	Attempt    fixtureAttempt
}

func writeFixtureAttempt(t *testing.T, location fixtureAttemptLocation) {
	t.Helper()
	fixture := location.Attempt
	startedAt := time.Date(2026, 9, 1, 0, 0, fixture.SampleIndex, 0, time.UTC)
	endedAt := startedAt.Add(time.Second)
	record := store.AttemptRecord{
		SchemaVersion: store.AttemptRecordSchemaVersion, RunID: location.RunID, InstanceID: location.InstanceID, AttemptID: fixture.ID,
		Source: fixtureAttemptSource(fixture), StartedAt: startedAt, EndedAt: endedAt,
		ResolvedContainerPlatform: fixture.ActualPlatform,
		Usage: store.AttemptUsage{
			InputTokens: fixtureUsage(fixture.Input), OutputTokens: fixtureUsage(fixture.Output), CachedInputTokens: fixtureUsage(fixture.Cached), TotalTokens: fixtureUsage(fixture.Total), ToolCalls: fixtureUsage(fixture.ToolCalls),
		},
		Timing: store.AttemptTiming{Provisioning: store.AttemptSpan{DurationMS: fixture.Provisioning}, Agent: store.AttemptSpan{DurationMS: fixture.Agent}, Grader: store.AttemptSpan{DurationMS: fixture.Grader}},
		Result: store.InstanceResult{FinalState: domain.InstanceStateSucceeded}, Artifacts: fixture.Artifacts,
	}
	path := filepath.Join(location.RunDir, "instances", location.InstanceID, "attempts", fixture.ID, "attempt.json")
	writeFixtureJSON(t, path, record)
}

func int64Pointer(value int64) *int64 { return &value }

func fixtureAttemptSource(fixture fixtureAttempt) store.AttemptSource {
	if fixture.Kind == store.AttemptWorkCarried {
		return store.AttemptSource{Kind: fixture.Kind, RunID: "source-run", InstanceID: "source-instance", AttemptID: fixture.ID}
	}
	return store.AttemptSource{Kind: fixture.Kind}
}

func fixtureUsage(value *int64) store.AttemptUsageField {
	if value == nil {
		return store.AttemptUsageField{}
	}
	return store.AttemptUsageField{Value: value, Source: usage.SourceTrajectory}
}
