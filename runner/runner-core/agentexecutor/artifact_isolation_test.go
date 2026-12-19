package agentexecutor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/store"
)

func TestTrajectoryArtifactsRemainIsolatedAcrossInstances(t *testing.T) {
	// Given: independent instances use the same artifact role in one store.
	ctx := context.Background()
	s := store.NewMemoryStore()
	at := time.Date(2026, 9, 12, 0, 0, 0, 0, time.UTC)
	instanceURIs := make(map[string]string)
	for _, runID := range []string{"first", "second"} {
		_, err := s.CreateRun(ctx, store.CreateRunInput{RunID: runID, ProjectID: "test", Bundle: validBundle(), At: at})
		if err != nil {
			t.Fatal(err)
		}
		claim, ok, err := s.ClaimPendingInstance(ctx, "worker", time.Minute, at)
		if err != nil || !ok {
			t.Fatalf("claim: ok=%v err=%v", ok, err)
		}
		e := Executor{artifactRoot: filepath.Join(t.TempDir(), runID)}
		payload := []byte(`{"run":"` + runID + `"}`)
		artifact, _, err := e.persistTrajectory(payload)
		if err != nil {
			t.Fatal(err)
		}
		instanceURIs[claim.Instance.InstanceID] = artifact.URI
		// When: both produced artifacts are finalized through the real store.
		err = s.FinalizeAttempt(ctx, store.FinalizeInput{
			RunID: runID, InstanceID: claim.Instance.InstanceID, AttemptID: claim.AttemptID,
			Artifacts: []store.Artifact{artifact}, Result: store.InstanceResult{FinalState: domain.InstanceStateCanceled},
		}, at)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(e.artifactRoot, "trajectory.json"))
		if err != nil || string(data) != string(payload) {
			t.Fatalf("payload isolation: %q, err=%v", data, err)
		}
	}
	// Then: every instance retains its own trajectory metadata, not the last one's.
	for instanceID, uri := range instanceURIs {
		artifacts, err := s.ListArtifacts(ctx, instanceID)
		if err != nil || len(artifacts) != 1 {
			t.Fatalf("artifacts for %s: %v, err=%v", instanceID, artifacts, err)
		}
		if artifacts[0].InstanceID != instanceID || artifacts[0].URI != uri {
			t.Errorf("trajectory crossed instances: got %s %s, want %s %s", artifacts[0].InstanceID, artifacts[0].URI, instanceID, uri)
		}
	}
}
