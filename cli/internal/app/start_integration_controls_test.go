package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/cli/internal/setup"
	"dawn.local/dawn/cli/internal/wizard"
)

type inspectingFixtureSession struct {
	*fixtureSetupSession
	inspection setup.StorageInspection
	err        error
	prepareErr error
}

func (s *inspectingFixtureSession) InspectStorage(wizard.Basics) (setup.StorageInspection, error) {
	return s.inspection, s.err
}

func (s *inspectingFixtureSession) Prepare(context.Context, wizard.Basics, func(wizard.Progress)) (wizard.Prepared, error) {
	return wizard.Prepared{}, s.prepareErr
}

func TestWizardConfigAdaptsBackendStorageInspectionAndPathErrors(t *testing.T) {
	raw := filepath.Join(".", "runs ")
	resolved := filepath.Join(t.TempDir(), "runs ")
	session := &inspectingFixtureSession{
		fixtureSetupSession: &fixtureSetupSession{},
		inspection:          setup.StorageInspection{Missing: []setup.StoragePath{{Role: setup.StorageOutput, RawPath: raw, ResolvedPath: resolved}}},
	}
	cfg := setupWizardConfig(session)
	inspection, err := cfg.InspectStorage(wizard.Basics{})
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.Missing) != 1 || inspection.Missing[0].Field != "output" || inspection.Missing[0].RawPath != raw || inspection.Missing[0].ResolvedPath != resolved {
		t.Fatalf("storage adapter changed backend identity: %#v", inspection)
	}

	session.err = &setup.PathError{Resource: setup.ResourceSelection, RawPath: "pack.json", ResolvedPath: "/resolved/pack.json", SuggestedRecovery: setup.RecoveryChooseSet, Detail: "unknown set"}
	_, err = cfg.InspectStorage(wizard.Basics{})
	var pathError *wizard.PathError
	if !errors.As(err, &pathError) || pathError.Field != "selection" || pathError.Recovery != wizard.RecoveryChooseSet || pathError.RawPath != "pack.json" || pathError.ResolvedPath != "/resolved/pack.json" {
		t.Fatalf("typed path error adapter lost recovery: %#v / %v", pathError, err)
	}

	session.prepareErr = &setup.PathError{Resource: setup.ResourceSuite, RawPath: "suite ", ResolvedPath: "/resolved/suite ", SuggestedRecovery: setup.RecoveryChooseSuite, Detail: "missing suite"}
	_, err = cfg.Prepare(context.Background(), wizard.Basics{}, nil)
	pathError = nil
	if !errors.As(err, &pathError) || pathError.Field != "suite" || pathError.Recovery != wizard.RecoveryChooseSuite {
		t.Fatalf("preparation path error was not adapted: %#v / %v", pathError, err)
	}
}

func TestWizardConfigInspectsSelectionPackAndDefersDockerDiscovery(t *testing.T) {
	pack := filepath.Join(t.TempDir(), "selection.json")
	if err := os.WriteFile(pack, []byte(`{"schema_version":1,"name":"fixture","source":{"repository":"example/synthetic","commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"sets":{"quick":{"purpose":"fast checks","n_tasks":1}},"tasks":[{"id":"case-one","suite":"suite-one","sets":["quick"],"evidence_files":[]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldList := listSetupDockerContexts
	t.Cleanup(func() { listSetupDockerContexts = oldList })
	loads := 0
	listSetupDockerContexts = func(context.Context, string) ([]string, error) {
		loads++
		return []string{"desktop-linux"}, nil
	}
	cfg := setupWizardConfig(&fixtureSetupSession{})
	if loads != 0 {
		t.Fatal("wizard config loaded Docker contexts eagerly")
	}
	inspected, err := cfg.InspectSelection(pack)
	if err != nil {
		t.Fatal(err)
	}
	if inspected.Path != pack || inspected.Name != "fixture" || len(inspected.Sets) != 1 || inspected.Sets[0].Name != "quick" || inspected.Sets[0].TaskCount != 1 {
		t.Fatalf("selection adapter lost metadata: %#v", inspected)
	}
	contexts, err := cfg.ListDockerContexts(context.Background())
	if err != nil || loads != 1 || len(contexts) != 1 || contexts[0] != "desktop-linux" {
		t.Fatalf("Docker context adapter = %#v / %v / loads=%d", contexts, err, loads)
	}
}
