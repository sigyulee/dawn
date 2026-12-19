package wizard

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func Test_RuntimePickerChange_rejects_inflight_start_preflight_and_rechecks_selected_path(t *testing.T) {
	for _, field := range []string{"output", "volume"} {
		t.Run(field, func(t *testing.T) {
			// Given — Start captured an old runtime-only path while preparation is ready.
			m := fixture()
			oldPath := filepath.Join(t.TempDir(), "old-"+field)
			selectedPath := filepath.Join(t.TempDir(), "selected-"+field)
			input := m.inputs[field]
			input.SetValue(oldPath)
			m.inputs[field] = input
			m.ready = true
			m.prepared = Prepared{ID: "ready", CaseCount: 1}
			m.preparedKey = PreparationKey(m.draft.Basics)
			var oldCheck tea.Cmd
			m, oldCheck = m.start()
			if oldCheck == nil || !m.checkingPaths {
				t.Fatal("Start did not launch the original path preflight")
			}
			oldID := m.pathCheckID

			// When — the same field changes through the picker before the old result arrives.
			m.picker = pickerState{open: true, field: field, mode: pickerDirectory}
			m = m.choosePickerEntry(selectedPath)
			m, staleCommand := m.receivePathCheck(pathCheckMsg{id: oldID, intent: pathCheckStart})

			// Then — readiness survives, but the old snapshot cannot start.
			if !m.ready || m.prepared.ID != "ready" || m.preparedKey == "" {
				t.Fatal("runtime picker change incorrectly invalidated preparation")
			}
			if m.checkingPaths || m.pathCheckID == oldID || m.started || staleCommand != nil {
				t.Fatal("runtime picker change admitted the stale Start path preflight")
			}

			// When — the user explicitly starts again.
			var currentCheck tea.Cmd
			m, currentCheck = m.start()

			// Then — a new preflight captures the selected raw path.
			if currentCheck == nil || !m.checkingPaths || m.pathCheckID <= oldID {
				t.Fatal("explicit Start did not launch a fresh path preflight")
			}
			if field == "output" && m.draft.OutputRoot != selectedPath {
				t.Fatal("fresh Start did not parse the selected output path")
			}
			if field == "volume" && m.draft.VolumeRoot != selectedPath {
				t.Fatal("fresh Start did not parse the selected volume path")
			}
		})
	}
}

func Test_RuntimePickerSameValue_keeps_inflight_path_preflight(t *testing.T) {
	// Given
	m := fixture()
	m.checkingPaths = true
	m.pathCheckID = 9
	cancelled := false
	m.cancelPathCheck = func() { cancelled = true }
	m.picker = pickerState{open: true, field: "output", mode: pickerDirectory}
	path := m.inputs["output"].Value()

	// When
	m = m.choosePickerEntry(path)

	// Then
	if cancelled || !m.checkingPaths || m.pathCheckID != 9 {
		t.Fatal("choosing the unchanged runtime path canceled the in-flight preflight")
	}
}

func Test_Start_rejects_ready_result_when_current_preparation_key_differs(t *testing.T) {
	// Given
	m := fixture()
	m.preparing = true
	m.generation = 7
	m.cancelPreparation = func() {}
	m, _ = m.receivePrepared(preparedMsg{generation: 7, prepared: Prepared{ID: "old-preparation", CaseCount: 1}})
	input := m.inputs[m.suiteIDs[0]]
	input.SetValue("/different-suite")
	m.inputs[m.suiteIDs[0]] = input

	// When
	m, command := m.start()

	// Then
	if m.started || command != nil {
		t.Fatal("Start accepted a preparation for different settings")
	}
}

func Test_Start_confirms_missing_runtime_storage_without_losing_readiness(t *testing.T) {
	// Given
	root := t.TempDir()
	suitePath := filepath.Join(root, "suite")
	if err := os.Mkdir(suitePath, 0o700); err != nil {
		t.Fatal(err)
	}
	missingOutput := filepath.Join(root, "runs")
	m := newModel(context.Background(), Config{Defaults: Draft{
		Basics: Basics{Name: "run", AuthMode: CodexToken, AuthValue: "secret", Suites: []string{suitePath}, Concurrency: 1, OutputRoot: missingOutput},
		Model:  "gpt-5.4", Effort: "medium", Samples: 1, TimeoutSeconds: 60, ExecutionMode: "full",
	}})
	m.preparing = true
	m.generation = 3
	m.cancelPreparation = func() {}
	m, _ = m.receivePrepared(preparedMsg{generation: 3, prepared: Prepared{ID: "ready", CaseCount: 1}})

	// When
	m, check := m.start()
	if check == nil {
		t.Fatal("Start skipped runtime path preflight")
	}
	next, follow := m.Update(check())
	m = requireModel(t, next)

	// Then
	if follow != nil || m.started || !m.ready {
		t.Fatal("runtime path confirmation changed readiness or started early")
	}
	if _, err := os.Stat(missingOutput); !os.IsNotExist(err) {
		t.Fatalf("runtime storage changed before confirmation: %v", err)
	}

	// When
	next, create := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	if create == nil {
		t.Fatal("runtime storage confirmation returned no create command")
	}
	next, quit := m.Update(create())
	m = requireModel(t, next)

	// Then
	if !m.started || quit == nil || !m.ready {
		t.Fatal("Start did not resume after confirmed runtime storage creation")
	}
	if _, err := os.Stat(missingOutput); err != nil {
		t.Fatalf("confirmed runtime storage was not created: %v", err)
	}
}
