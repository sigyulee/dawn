package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func testSession(t *testing.T) (*Session, wizard.Draft) {
	t.Helper()
	home := t.TempDir()
	docker := filepath.Join(home, "docker")
	writeFixture(t, docker, "#!/bin/sh\nprintf '27.0\\n/var/lib/docker\\n'\n", 0700)
	definition, err := filepath.Abs("../../../configs/agent-definitions/codex")
	if err != nil {
		t.Fatal(err)
	}
	session, err := New(Config{Home: home, DockerBinary: docker, DefinitionPath: definition, PrepareImages: func(_ context.Context, _ localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		return cases, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	draft := session.Defaults()
	draft.AuthMode = wizard.OpenAIKey
	draft.AuthValue = "test-selected-key"
	draft.Suites = []string{createSuite(t, home, "first")}
	return session, draft
}

func createSuite(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	writeFixture(t, filepath.Join(path, "suite.toml"), "kind = \"test_suite\"\nname = \""+name+"\"\ncases = [\"case-one\"]\n", 0600)
	casePath := filepath.Join(path, "cases", "case-one")
	writeFixture(t, filepath.Join(casePath, "case.toml"), "kind = \"test_case\"\nname = \"case-one\"\nimage = \"alpine@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\nagent_cwd = \"/workspace\"\ntest_cwd = \"/workspace\"\ntest_timeout_seconds = 20\n", 0600)
	writeFixture(t, filepath.Join(casePath, "prompt.md"), "original case input", 0600)
	writeFixture(t, filepath.Join(casePath, "tests", "test.sh"), "#!/bin/sh\nexit 0\n", 0700)
	return path
}

func writeFixture(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestPreparationCapsImageWorkersAcrossSuites(t *testing.T) {
	// Given
	session, draft := testSession(t)
	draft.Suites = append(draft.Suites, createSuite(t, session.config.Home, "second"))
	draft.Concurrency = 9
	workers, cases := 0, 0
	session.config.PrepareImages = func(_ context.Context, cfg localexecutor.ImagePrepareConfig, input []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		workers = cfg.MaxConcurrency
		cases = len(input)
		return input, nil
	}
	// When
	prepared, err := session.Prepare(context.Background(), draft.Basics, func(wizard.Progress) {})
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if workers != 2 || cases != 2 || prepared.ID == "" || prepared.CaseCount != 2 {
		t.Fatal("preparation did not share a bounded image worker pool")
	}
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
	if err != nil {
		t.Fatal(err)
	}
	if run.Bundle.ResolvedSnapshot.Execution.MaxConcurrency != 9 || len(run.Bundle.Source.Suites) != 2 || len(run.Bundle.ResolvedSnapshot.Cases) != 2 {
		t.Fatal("multiple suites lost the single global execution limit")
	}
}

func TestCancelledPreparationCannotPublish(t *testing.T) {
	// Given
	session, draft := testSession(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session.config.PrepareImages = func(_ context.Context, _ localexecutor.ImagePrepareConfig, input []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		cancel()
		return input, nil
	}
	// When
	prepared, err := session.Prepare(ctx, draft.Basics, func(wizard.Progress) {})
	// Then
	if !errors.Is(err, context.Canceled) || prepared.ID != "" || len(session.prepared) != 0 {
		t.Fatal("cancelled preparation was published")
	}
}

func TestInvalidCaseFailsBeforeDockerPreparation(t *testing.T) {
	// Given
	session, draft := testSession(t)
	path := filepath.Join(draft.Suites[0], "cases", "case-one", "case.toml")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, path, strings.ReplaceAll(string(body), "agent_cwd = \"/workspace\"", "agent_cwd = \"\""), 0600)
	warmed := false
	session.config.PrepareImages = func(_ context.Context, _ localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		warmed = true
		return cases, nil
	}
	session.config.DockerBinary = "/nonexistent-docker-must-not-run"
	// When
	_, err = session.Prepare(context.Background(), draft.Basics, nil)
	// Then
	if err == nil || !strings.Contains(err.Error(), "agent_cwd") || warmed {
		t.Fatalf("case validation did not precede Docker: %v", err)
	}
}

func TestSetupRejectsNonLocalSuitePaths(t *testing.T) {
	session, draft := testSession(t)
	for _, source := range []string{"https://example.invalid/suite", "git::https://example.invalid/repo//suite", "ssh://example.invalid/suite", "selection::https://example.invalid/pack.json#set"} {
		draft.Suites = []string{source}
		if _, err := session.normalizeBasics(draft.Basics); err == nil || !strings.Contains(err.Error(), "local") {
			t.Fatalf("expected local path validation for %q, got %v", source, err)
		}
	}
}
