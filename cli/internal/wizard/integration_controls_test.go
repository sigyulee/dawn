package wizard

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"dawn.local/dawn/runner/runner-core/platform"
)

func TestStorageInspectionDrivesConfirmationBeforePreparation(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "backend-resolved-runs")
	called := false
	m := newModel(context.Background(), Config{
		Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, AuthValue: "fixture", Suites: []string{"https://example.com/suite"}, Concurrency: 1, OutputRoot: "raw-runs"}},
		InspectStorage: func(basics Basics) (StorageInspection, error) {
			if basics.OutputRoot != "raw-runs" {
				t.Fatalf("inspection received output %q", basics.OutputRoot)
			}
			return StorageInspection{Missing: []StoragePath{{Field: "output", RawPath: "raw-runs", ResolvedPath: missing}}}, nil
		},
		Prepare: func(context.Context, Basics, func(Progress)) (Prepared, error) {
			called = true
			return Prepared{ID: "prepared"}, nil
		},
	})

	m, check := m.beginPreparation()
	next, follow := m.Update(check())
	m = requireModel(t, next)
	if follow != nil || called || m.confirmation == nil {
		t.Fatal("preparation ran before backend storage confirmation")
	}
	if got := m.confirmation.missing[0].path; got != missing {
		t.Fatalf("confirmation path = %q, want backend resolved %q", got, missing)
	}
}

func TestSelectionPackPickerInspectsMetadataAndChoosesNamedSet(t *testing.T) {
	pack := filepath.Join(t.TempDir(), "selection \t.json")
	if err := os.WriteFile(pack, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	inspections := 0
	m := newModel(context.Background(), Config{
		Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, Suites: []string{pack}, Concurrency: 1}},
		InspectSelection: func(path string) (SelectionPack, error) {
			inspections++
			if path != pack {
				t.Fatalf("inspected path = %q, want literal %q", path, pack)
			}
			return SelectionPack{Path: path, Name: "fixture", Sets: []SelectionSet{{Name: "quick", TaskCount: 3, Purpose: "빠른 회귀 확인"}}}, nil
		},
	})
	m.focus = slices.Index(m.fields(), m.suiteIDs[0])
	m.syncFocus()

	next, load := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	next, _ = m.Update(load())
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = requireModel(t, next)
	next, inspect := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	if inspect == nil || inspections != 0 {
		t.Fatal("pack metadata inspection was not explicit and asynchronous")
	}
	next, _ = m.Update(inspect())
	m = requireModel(t, next)
	if inspections != 1 || m.picker.mode != pickerSelectionSet || !strings.Contains(m.View().Content, "quick") || !strings.Contains(m.View().Content, "3개") {
		t.Fatalf("selection sets were not displayed from inspected metadata:\n%s", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	want := "selection::" + pack + "#quick"
	if got := m.inputValue(m.suiteIDs[0]); got != want {
		t.Fatalf("selected source = %q, want %q", got, want)
	}
}

func TestDockerContextPickerLoadsOnlyOnExplicitOpen(t *testing.T) {
	loads := 0
	m := newModel(context.Background(), Config{
		Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, Suites: []string{"https://example.com/suite"}, Concurrency: 1}},
		ListDockerContexts: func(context.Context) ([]string, error) {
			loads++
			return []string{"desktop-linux", "remote-arm"}, nil
		},
	})
	if loads != 0 {
		t.Fatal("Docker contexts loaded without an explicit picker action")
	}
	m.focus = slices.Index(m.fields(), "docker")
	m.syncFocus()
	next, load := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = requireModel(t, next)
	if load == nil || loads != 0 {
		t.Fatal("Docker picker did not defer context discovery")
	}
	next, _ = m.Update(load())
	m = requireModel(t, next)
	if loads != 1 || !strings.Contains(m.View().Content, "desktop-linux") {
		t.Fatalf("Docker contexts were not rendered:\n%s", m.View().Content)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	if got := m.inputs["docker"].Value(); got != "remote-arm" {
		t.Fatalf("selected Docker context = %q", got)
	}
}

func TestExecutionControlsHaveDocumentedPreparationSemantics(t *testing.T) {
	m := fixture()
	for _, field := range []string{"target", "profile", "codex-version", "agent-deadline", "input-stop", "output-stop", "total-stop"} {
		if !slices.Contains(m.fields(), field) {
			t.Fatalf("single-page form omitted %q", field)
		}
	}
	m.ready = true
	m.prepared = Prepared{ID: "ready"}
	m.focus = slices.Index(m.fields(), "target")
	m.syncFocus()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = requireModel(t, next)
	if m.draft.TargetPlatform != platform.Target(platform.PlatformLinuxARM64) || m.ready {
		t.Fatalf("target selector did not invalidate preparation: target=%q ready=%v", m.draft.TargetPlatform, m.ready)
	}
	m.ready = true
	m.prepared = Prepared{ID: "ready"}
	m.focus = slices.Index(m.fields(), "profile")
	m.syncFocus()
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = requireModel(t, next)
	if m.draft.ExecutionProfile != "clean" || !m.ready {
		t.Fatalf("runtime profile changed prep state: profile=%q ready=%v", m.draft.ExecutionProfile, m.ready)
	}
}

func TestPreparedStatusShowsActualEmulationPolicy(t *testing.T) {
	m := fixture()
	m.ready = true
	m.prepared = Prepared{ID: "ready", CaseCount: 2, SuitePaths: []string{"suite"}, Platform: &platform.Policy{
		Requested: platform.Target(platform.PlatformLinuxAMD64), DaemonNative: platform.PlatformLinuxARM64,
		Effective: platform.PlatformLinuxAMD64, Mode: platform.ModeEmulation,
	}}
	status, _ := m.statusText()
	for _, value := range []string{"linux/amd64", "linux/arm64", "emulation"} {
		if !strings.Contains(status, value) {
			t.Fatalf("prepared status omitted %q: %s", value, status)
		}
	}
}

func TestRuntimeParsesOptionalBudgetsAndExactCodexVersion(t *testing.T) {
	m := fixture()
	values := m.values()
	values["codex-version"] = "0.154.0-beta.2"
	values["agent-deadline"] = "45"
	values["input-stop"] = "1000"
	values["output-stop"] = "200"
	values["total-stop"] = "1100"
	draft, fieldErrors := parseRuntime(values, m.draft)
	if len(fieldErrors) != 0 {
		t.Fatalf("valid controls rejected: %#v", fieldErrors)
	}
	if draft.CodexVersion != "0.154.0-beta.2" || draft.AgentDeadlineSeconds != 45 || draft.ObservedInputTokens != 1000 || draft.ObservedOutputTokens != 200 || draft.ObservedTotalTokens != 1100 {
		t.Fatalf("runtime controls lost: %#v", draft)
	}
	values["codex-version"] = "^0.154"
	clean := m.draft
	clean.ExecutionProfile = "clean"
	_, fieldErrors = parseRuntime(values, clean)
	if fieldErrors["codex-version"] == "" {
		t.Fatal("clean Codex version range was accepted instead of an exact pin")
	}
}

func TestTypedPreparationPathErrorFocusesRecoverableField(t *testing.T) {
	m := fixture()
	m.preparing = true
	m.generation = 4
	m.cancelPreparation = func() {}
	raw := m.inputValue(m.suiteIDs[0])
	err := &PathError{Field: "suite", RawPath: raw, ResolvedPath: "/resolved/missing-suite", Recovery: RecoveryChooseSuite, Detail: "selected suite directory is unavailable"}
	m, _ = m.receivePrepared(preparedMsg{generation: 4, err: err})
	if m.errors[m.suiteIDs[0]] == "" || m.fields()[m.focus] != m.suiteIDs[0] || m.inputValue(m.suiteIDs[0]) != raw {
		t.Fatalf("typed path recovery lost source or focus: errors=%#v focus=%q value=%q", m.errors, m.fields()[m.focus], m.inputValue(m.suiteIDs[0]))
	}
}
