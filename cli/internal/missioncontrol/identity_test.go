package missioncontrol

import (
	"context"
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
)

func TestCaseLabelShowsOriginalIdentityAndSample(t *testing.T) {
	instance := store.Instance{InstanceKey: "hash::shared#2", SampleCount: 3, SampleIndex: 2, Case: runbundle.Case{CaseID: "hash::shared", OriginalCaseID: "shared"}}
	if got := displayInstanceLabel(instance); got != "shared#2" {
		t.Fatalf("unreadable identity: %s", got)
	}
}

func TestDashboardShowsEnteredRunName(t *testing.T) {
	m := newModel(context.Background(), Config{})
	m.applySnapshot(runnerapi.RunSnapshot{Run: store.Run{RunID: "internal-id", Name: "새벽 평가"}})
	if got := m.renderHeader(100); !strings.Contains(got, "새벽 평가") {
		t.Fatalf("run name lost: %s", got)
	}
}

func TestHeaderExposesConfiguredModelAndEffort(t *testing.T) {
	m := newModel(context.Background(), Config{})
	var bundle runbundle.Bundle
	bundle.ResolvedSnapshot.Agent.Config = agentdef.ConfigSpec{Input: map[string]any{"config_toml": "model = 'custom-handle'\nmodel_reasoning_effort = 'high'\n"}}
	m.applySnapshot(runnerapi.RunSnapshot{Run: store.Run{RunID: "id", Bundle: bundle}})
	if got := plainText(m.renderHeader(120)); !strings.Contains(got, "custom-handle") || !strings.Contains(got, "high") {
		t.Fatalf("model selection not visible: %s", got)
	}
}

func TestTerminalCaseKeepsItsTestEvidenceVisible(t *testing.T) {
	m := newModel(context.Background(), Config{Source: &fakeMissionSource{text: ArtifactText{Text: "fixture-test-evidence"}}})
	m.applySnapshot(runnerapi.RunSnapshot{Instances: []runnerapi.InstanceSnapshot{{Instance: store.Instance{InstanceID: "case", State: "succeeded"}, Artifacts: []store.Artifact{{ArtifactID: "out", Role: store.ArtifactRoleTestStdout, StoreKey: "test/out"}}}}})
	cmd := m.maybeLoadSelectedLog()
	if cmd == nil {
		t.Fatal("terminal case did not load test output")
	}
	m.Update(cmd())
	if !strings.Contains(m.logText, "fixture-test-evidence") {
		t.Fatalf("test evidence missing: %s", m.logText)
	}
}
