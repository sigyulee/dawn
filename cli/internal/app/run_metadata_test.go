package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/cli/internal/missioncontrol"
	"dawn.local/dawn/cli/internal/setup"
	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-local/localexecutor"
	"dawn.local/dawn/runner/runner-local/localrunner"
)

func TestCleanCustomBindPreflightRequiresObservedEmptyInventory(t *testing.T) {
	bundle := validRemoteSuiteRunBundle(t)
	bundle.ResolvedSnapshot.Agent.Config.Input["execution_profile"] = "clean"
	bundle.ResolvedSnapshot.Agent.Config.Input["codex_version"] = "0.154.0"

	tests := []struct {
		name  string
		known bool
		binds map[string]string
		want  string
	}{
		{name: "missing inventory", want: "inventory was not observed"},
		{name: "actual custom bind", known: true, binds: map[string]string{"/host": "/container"}, want: "requires zero custom agent binds"},
		{name: "observed zero", known: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateExecutionPreflight(localRunRequest{
				Submit:                   runnerapi.SubmitInput{Bundle: bundle},
				Executor:                 localexecutor.Config{Binds: test.binds},
				CustomBindInventoryKnown: test.known,
			})
			if test.want == "" && err != nil {
				t.Fatalf("validateExecutionPreflight() error = %v", err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("validateExecutionPreflight() error = %v, want %q", err, test.want)
			}
		})
	}
}

type metadataOrderingService struct {
	runnerapi.Service
	outputDir string
	started   bool
	t         *testing.T
}

func (s *metadataOrderingService) SubmitRun(_ context.Context, in runnerapi.SubmitInput) (store.Run, error) {
	if err := os.MkdirAll(filepath.Join(in.OutputDir, "internal"), 0o755); err != nil {
		return store.Run{}, err
	}
	s.outputDir = in.OutputDir
	return store.Run{RunID: in.RunID}, nil
}

func (s *metadataOrderingService) Start(_ context.Context) {
	for _, name := range []string{"execution-preflight.json", "preparation.json"} {
		if _, err := os.Stat(filepath.Join(s.outputDir, "internal", name)); err != nil {
			s.t.Errorf("%s was not durable before Start: %v", name, err)
		}
	}
	s.started = true
}

func (s *metadataOrderingService) GetRunSnapshot(_ context.Context, _ string, _ runnerapi.SnapshotOptions) (runnerapi.RunSnapshot, error) {
	return runnerapi.RunSnapshot{}, nil
}

func (s *metadataOrderingService) GetInstanceSnapshot(_ context.Context, _ string, _ runnerapi.SnapshotOptions) (runnerapi.InstanceSnapshot, error) {
	return runnerapi.InstanceSnapshot{}, nil
}

func (s *metadataOrderingService) WaitForTerminalRun(_ context.Context, runID string, _ time.Duration) (store.Run, error) {
	return store.Run{RunID: runID, State: domain.RunStateCompleted}, nil
}

func TestExecuteLocalRunWritesSafeCurrentRunMetadataBeforeStart(t *testing.T) {
	originalExecutor, originalService, originalMonitor := newLocalExecutor, newLocalRunnerService, launchMissionControl
	t.Cleanup(func() {
		newLocalExecutor, newLocalRunnerService, launchMissionControl = originalExecutor, originalService, originalMonitor
	})
	newLocalExecutor = func(localexecutor.Config) (engine.Executor, error) { return fakeExecutor{}, nil }
	service := &metadataOrderingService{t: t}
	newLocalRunnerService = func(localrunner.Config) (runnerapi.Service, error) { return service, nil }
	launchMissionControl = func(_ context.Context, cfg missioncontrol.Config) (missioncontrol.Outcome, error) {
		return missioncontrol.Outcome{FinalRun: store.Run{RunID: cfg.RunID, State: domain.RunStateCompleted}}, nil
	}
	bundle := validRemoteSuiteRunBundle(t)
	bundle.ResolvedSnapshot.Agent.Config.Input["execution_profile"] = "ordinary"
	bundle.ResolvedSnapshot.Agent.Config.Input["codex_version"] = "0.154.0"
	sourceMS, imageMS := int64(17), int64(29)
	outputDir := filepath.Join(t.TempDir(), "run")

	err := New(&bytes.Buffer{}, &bytes.Buffer{}).executeLocalRun(context.Background(), localRunRequest{
		Submit:                   runnerapi.SubmitInput{RunID: "run_metadata", OutputDir: outputDir, ProjectID: "local", CreatedByUser: "local", Bundle: bundle},
		CustomBindInventoryKnown: true,
		PreparationTimings:       &setup.PreparationTimings{SourceMilliseconds: &sourceMS, ImageMilliseconds: &imageMS},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !service.started {
		t.Fatal("service did not start")
	}

	var preflight map[string]any
	readJSONTestFile(t, filepath.Join(outputDir, "internal", "execution-preflight.json"), &preflight)
	if preflight["schema_version"] != "dawn.execution-preflight/v1" || preflight["execution_profile"] != "ordinary" || preflight["requested_cli_version"] != "0.154.0" || preflight["custom_bind_inventory"] != "observed" || preflight["custom_bind_count"] != float64(0) {
		t.Fatalf("execution preflight = %#v", preflight)
	}
	var preparation map[string]any
	readJSONTestFile(t, filepath.Join(outputDir, "internal", "preparation.json"), &preparation)
	if preparation["schema_version"] != "dawn.preparation/v1" || preparation["source_milliseconds"] != float64(17) || preparation["image_milliseconds"] != float64(29) {
		t.Fatalf("preparation = %#v", preparation)
	}
	body, err := os.ReadFile(filepath.Join(outputDir, "internal", "execution-preflight.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte("/host")) || bytes.Contains(body, []byte("secret")) {
		t.Fatalf("unsafe preflight bytes: %s", body)
	}
}

func TestWritePreparationMetadataKeepsUnknownValuesNull(t *testing.T) {
	outputDir := t.TempDir()
	if err := writeRunMetadata(outputDir, runMetadata{
		Execution:   executionPreflightRecord{SchemaVersion: "dawn.execution-preflight/v1", ExecutionProfile: "ordinary", CustomBindInventory: "observed"},
		Preparation: &setup.PreparationTimings{},
	}); err != nil {
		t.Fatal(err)
	}
	var preparation map[string]any
	readJSONTestFile(t, filepath.Join(outputDir, "internal", "preparation.json"), &preparation)
	if value, exists := preparation["source_milliseconds"]; !exists || value != nil {
		t.Fatalf("source_milliseconds = %#v, exists=%t", value, exists)
	}
	if value, exists := preparation["image_milliseconds"]; !exists || value != nil {
		t.Fatalf("image_milliseconds = %#v, exists=%t", value, exists)
	}
}

func readJSONTestFile(t *testing.T, path string, destination any) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, destination); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}
