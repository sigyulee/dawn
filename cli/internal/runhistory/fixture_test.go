package runhistory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runresults"
)

type fixtureRun struct {
	ID                string
	Name              string
	CreatedAt         time.Time
	Model             string
	Effort            string
	RequestedPlatform platform.Target
	ExecutionProfile  string
	CodexVersion      string
	ObservedVersion   string
	SamplesPerCase    int
	Cases             []fixtureCase
	Attempts          []fixtureAttempt
}

type fixtureCase struct {
	ID                  string
	Suite               string
	TaskFingerprint     string
	ProtocolFingerprint string
	EffectivePlatform   platform.Platform
	Samples             []domain.InstanceState
}

func writeFixtureRun(t *testing.T, root string, fixture fixtureRun) string {
	t.Helper()
	runDir := filepath.Join(root, fixture.ID)
	internalDir := filepath.Join(runDir, "internal")
	if err := os.MkdirAll(internalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if fixture.SamplesPerCase == 0 {
		fixture.SamplesPerCase = 1
	}
	bundle := fixtureBundle(t, fixture)
	instances, instanceIDs := fixtureInstances(fixture)
	results := runresults.Summary{
		RunID:          fixture.ID,
		State:          domain.RunStateCompleted,
		TotalCases:     len(fixture.Cases),
		TotalInstances: len(instances),
		SamplesPerCase: fixture.SamplesPerCase,
		Instances:      instances,
		Cases:          []runresults.CaseSummary{},
	}
	startedAt := fixture.CreatedAt.Add(time.Second)
	endedAt := fixture.CreatedAt.Add(2 * time.Second)
	manifest := struct {
		RunID     string          `json:"run_id"`
		State     domain.RunState `json:"state"`
		CreatedAt time.Time       `json:"created_at"`
		StartedAt *time.Time      `json:"started_at"`
		EndedAt   *time.Time      `json:"ended_at"`
	}{fixture.ID, domain.RunStateCompleted, fixture.CreatedAt, &startedAt, &endedAt}
	writeFixtureJSON(t, filepath.Join(internalDir, "bundle.json"), bundle)
	writeFixtureJSON(t, filepath.Join(internalDir, "manifest.json"), manifest)
	writeFixtureJSON(t, filepath.Join(runDir, "results.json"), results)
	for _, attempt := range fixture.Attempts {
		instanceID := instanceIDs[fixtureInstanceKey(attempt.CaseID, attempt.SampleIndex)]
		writeFixtureAttempt(t, fixtureAttemptLocation{RunDir: runDir, RunID: fixture.ID, InstanceID: instanceID, Attempt: attempt})
	}
	return runDir
}

func fixtureBundle(t *testing.T, fixture fixtureRun) runbundle.Bundle {
	t.Helper()
	cases := make([]runbundle.Case, 0, len(fixture.Cases))
	instanceSpecs := make([]runbundle.InstanceSpec, 0)
	for caseOrdinal, item := range fixture.Cases {
		bundleCase := runbundle.Case{
			CaseID: item.ID, SuiteName: item.Suite, OriginalCaseID: item.ID,
			Image: "sha256:" + strings.Repeat("5", 64), InitialPrompt: "fixture prompt " + item.TaskFingerprint,
			AgentCwd: "/workspace", TestCommand: []string{"sh", "tests.sh", item.ProtocolFingerprint}, TestCwd: "/workspace", TestTimeoutSecond: 60,
			TestAssets: runbundle.TestAssets{ArchiveTGZSHA256: strings.Repeat("2", 64)}, TargetPlatform: fixture.RequestedPlatform,
		}
		if item.EffectivePlatform != "" {
			bundleCase.PreparedImageID = "sha256:" + strings.Repeat("6", 64)
			bundleCase.ResolvedImageDigest = "sha256:" + strings.Repeat("5", 64)
			bundleCase.ImagePlatform = item.EffectivePlatform
		}
		provenance, err := runbundle.NewCaseProvenance(runbundle.CaseProvenanceInput{
			Case: bundleCase, Source: runbundle.SourceProvenance{Kind: runbundle.SourceProvenanceLocal, ContentSHA256: item.TaskFingerprint},
			OriginalSuite: item.Suite, OriginalCaseID: item.ID, AdapterVersion: "fixture-v1",
		})
		if err != nil {
			t.Fatal(err)
		}
		bundleCase.Provenance = &provenance
		cases = append(cases, bundleCase)
		for sampleIndex := range item.Samples {
			instanceSpecs = append(instanceSpecs, runbundle.InstanceSpec{InstanceKey: fixtureInstanceKey(item.ID, sampleIndex+1), CaseID: item.ID, CaseOrdinal: caseOrdinal, SampleIndex: sampleIndex + 1, SampleCount: len(item.Samples)})
		}
	}
	return runbundle.Bundle{
		SchemaVersion: runbundle.SchemaVersionV1,
		BundleID:      "bundle-" + fixture.ID,
		CreatedAt:     fixture.CreatedAt,
		Source:        runbundle.Source{Kind: runbundle.SourceKindLocalFiles},
		ResolvedSnapshot: runbundle.ResolvedSnapshot{
			Name:      fixture.Name,
			Execution: runbundle.Execution{Mode: runbundle.ExecutionModeFull, MaxConcurrency: 2, RetryCount: 1, InstanceTimeoutSecond: 180, SamplesPerCase: fixture.SamplesPerCase, TargetPlatform: fixture.RequestedPlatform},
			Agent: runbundle.Agent{Config: agentdef.ConfigSpec{
				Name: "fixture-agent", Mode: agentdef.ConfigModeUnified,
				Unified: &agentdef.UnifiedSpec{Model: fixture.Model, ReasoningLevel: fixture.Effort},
				Input:   map[string]any{"api_key": "FIXTURE_SECRET", "execution_profile": fixture.ExecutionProfile, "codex_version": fixture.CodexVersion},
			}},
			RunDefaults: runbundle.RunDefault{Env: map[string]string{"SECRET": "FIXTURE_ENV_SECRET"}},
			Cases:       cases, Instances: instanceSpecs,
		},
	}
}

func fixtureInstances(fixture fixtureRun) ([]runresults.InstanceSummary, map[string]string) {
	instances := make([]runresults.InstanceSummary, 0)
	ids := make(map[string]string)
	ordinal := 0
	for caseOrdinal, item := range fixture.Cases {
		for sampleIndex, state := range item.Samples {
			key := fixtureInstanceKey(item.ID, sampleIndex+1)
			instanceID := fixture.ID + "-inst-" + key
			ids[key] = instanceID
			instances = append(instances, runresults.InstanceSummary{InstanceID: instanceID, Ordinal: ordinal, InstanceKey: key, CaseID: item.ID, CaseOrdinal: caseOrdinal, SampleIndex: sampleIndex + 1, SampleCount: len(item.Samples), FinalState: state, InstalledVersion: fixture.ObservedVersion, RuntimeMS: int64(100 + ordinal)})
			ordinal++
		}
	}
	return instances, ids
}

func writeFixtureJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fixtureInstanceKey(caseID string, sampleIndex int) string {
	return caseID + "#" + strconv.Itoa(sampleIndex)
}
