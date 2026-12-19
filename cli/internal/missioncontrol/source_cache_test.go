package missioncontrol

import (
	"context"
	"testing"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
)

func TestPollingReusesImmutableBundleButUpdatesRunState(t *testing.T) {
	backend := &fakeSnapshotSource{runSnapshot: runnerapi.RunSnapshot{Run: store.Run{RunID: "one", State: domain.RunStateRunning, Bundle: runbundle.Bundle{SchemaVersion: "1.0", BundleID: "large-bundle"}}}}
	source, err := NewLocalSource(backend, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.GetRunSnapshot(context.Background(), "one"); err != nil {
		t.Fatal(err)
	}
	backend.runSnapshot.Run.Bundle = runbundle.Bundle{}
	backend.runSnapshot.Run.State = domain.RunStateCompleted
	snapshot, err := source.GetRunSnapshot(context.Background(), "one")
	if err != nil {
		t.Fatal(err)
	}
	if backend.runOpts.IncludeBundle || snapshot.Run.Bundle.BundleID != "large-bundle" || snapshot.Run.State != domain.RunStateCompleted {
		t.Fatal("polling recopied bundle or lost current state")
	}
}
