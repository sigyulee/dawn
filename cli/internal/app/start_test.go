package app

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/setup"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

type fixtureSetupSession struct {
	defaults wizard.Draft
	built    setup.PreparedRun
	saved    wizard.Draft
	builds   int
}

func (s *fixtureSetupSession) Defaults() wizard.Draft { return s.defaults }
func (s *fixtureSetupSession) Prepare(_ context.Context, _ wizard.Basics, _ func(wizard.Progress)) (wizard.Prepared, error) {
	return wizard.Prepared{ID: "prepared-fixture", CaseCount: 2}, nil
}
func (s *fixtureSetupSession) Build(_ context.Context, result wizard.Result) (setup.PreparedRun, error) {
	s.builds++
	return s.built, nil
}
func (s *fixtureSetupSession) SaveDefaults(draft wizard.Draft) error { s.saved = draft; return nil }

func TestNoArgsWithoutTerminalPrintsHelp(t *testing.T) {
	oldTerminal, oldSession := wizardTerminal, newSetupSession
	t.Cleanup(func() { wizardTerminal, newSetupSession = oldTerminal, oldSession })
	wizardTerminal = func(io.Writer) bool { return false }
	newSetupSession = func(setup.Config) (setupSession, error) {
		t.Fatal("non-terminal help attempted setup")
		return nil, nil
	}
	var out bytes.Buffer
	if err := New(&out, &out).Run(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "dawn run") {
		t.Fatal("help not printed")
	}
}

func TestExplicitWizardRequiresTerminal(t *testing.T) {
	old := wizardTerminal
	t.Cleanup(func() { wizardTerminal = old })
	wizardTerminal = func(io.Writer) bool { return false }
	for _, command := range []string{"start", "wizard"} {
		var out bytes.Buffer
		err := New(&out, &out).Run(context.Background(), []string{command})
		if err == nil || !strings.Contains(err.Error(), "requires an interactive terminal") {
			t.Fatalf("%s: %v", command, err)
		}
	}
}

func TestResolveSetupPathPreservesLiteralBoundaryWhitespace(t *testing.T) {
	raw := filepath.Join(t.TempDir(), "selected-cache \t")
	want, err := filepath.Abs(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveSetupPath(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("resolved setup path = %q, want literal %q", got, want)
	}
}

func TestNoArgsTerminalBuildsAndRunsWithoutSecondConfirmation(t *testing.T) {
	captured := captureRunEngine(t)
	oldTerminal, oldSession, oldWizard, oldProvider, oldID, oldConfirm := wizardTerminal, newSetupSession, launchSetupWizard, newCachedAgentServerProvider, newRunID, launchRunConfirmation
	t.Cleanup(func() {
		wizardTerminal, newSetupSession, launchSetupWizard, newCachedAgentServerProvider, newRunID, launchRunConfirmation = oldTerminal, oldSession, oldWizard, oldProvider, oldID, oldConfirm
	})
	root := t.TempDir()
	t.Setenv("DAWN_HOME", filepath.Join(root, "home"))
	t.Setenv("DAWN_AGENT_DEFINITION", filepath.Join(root, "definition"))
	session := &fixtureSetupSession{defaults: wizard.Draft{Basics: wizard.Basics{Name: "selected", AuthMode: wizard.CodexToken, AuthValue: "private-fixture"}}, built: setup.PreparedRun{Name: "selected", CacheRoot: filepath.Join(root, "selected-cache"), OutputRoot: filepath.Join(root, "runs"), Bundle: runbundle.Bundle{ResolvedSnapshot: runbundle.ResolvedSnapshot{Execution: runbundle.Execution{MaxConcurrency: 4}}}, Executor: localexecutor.Config{DockerBinary: "selected-docker", DockerContext: "selected-context", AuthMode: "codex_access_token", Env: map[string]string{"CODEX_ACCESS_TOKEN": "private-fixture"}}}}
	wizardTerminal = func(io.Writer) bool { return true }
	newSetupSession = func(cfg setup.Config) (setupSession, error) {
		if cfg.Home != filepath.Join(root, "home") || cfg.DefinitionPath != filepath.Join(root, "definition") {
			t.Fatal("setup path override lost")
		}
		return session, nil
	}
	launchSetupWizard = func(ctx context.Context, cfg wizard.Config) (wizard.Result, error) {
		prepared, err := cfg.Prepare(ctx, cfg.Defaults.Basics, func(wizard.Progress) {})
		return wizard.Result{Draft: cfg.Defaults, Prepared: prepared}, err
	}
	provider := &stubAgentServerBinaryProvider{}
	newCachedAgentServerProvider = func(cache string) (localexecutor.AgentServerBinaryProvider, error) {
		if cache != filepath.Join(root, "selected-cache") {
			t.Fatal("selected cache lost")
		}
		return provider, nil
	}
	newRunID = func() (string, error) { return "run_unique", nil }
	launchRunConfirmation = func(io.Writer, runConfirmationSpec) (bool, error) {
		t.Fatal("wizard start asked a second confirmation")
		return false, nil
	}
	var out bytes.Buffer
	if err := New(&out, &out).Run(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if session.builds != 1 || captured.services != 1 || captured.service.EngineConfig.WorkerCount != 4 {
		t.Fatal("wizard did not use shared engine")
	}
	if captured.source.submitInput.RunID != "run_unique" || captured.source.submitInput.OutputDir != filepath.Join(root, "runs", "run_unique") || captured.executor.AgentServerBinaryProvider != provider {
		t.Fatal("run destination/provider lost")
	}
	if session.saved.AuthValue != "" || strings.Contains(out.String(), "private-fixture") {
		t.Fatal("wizard credential reached defaults or public output")
	}
}
