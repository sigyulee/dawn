package setup

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
)

func TestBuildUsesImmutablePreparedCasesAndTransientCredentials(t *testing.T) {
	// Given
	session, draft := testSession(t)
	prepared, err := session.Prepare(context.Background(), draft.Basics, func(wizard.Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(draft.Suites[0], "cases", "case-one", "prompt.md"), "changed after preparation", 0600)
	draft.Model = "custom/org-model"
	draft.Effort = "xhigh"
	draft.Samples = 3
	draft.Concurrency = 4
	draft.TimeoutSeconds = 77
	draft.RetryCount = 0
	// When
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if run.Bundle.ResolvedSnapshot.Cases[0].InitialPrompt != "original case input" || len(run.Bundle.ResolvedSnapshot.Instances) != 3 {
		t.Fatal("build reread changed source or lost samples")
	}
	if run.Executor.Env["OPENAI_API_KEY"] != "test-selected-key" || run.Executor.AuthMode != "openai_api_key" {
		t.Fatal("selected authentication was not routed transiently")
	}
	body, err := json.Marshal(run.Bundle)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "test-selected-key") {
		t.Fatal("bundle persisted selected credential")
	}
	execution := run.Bundle.ResolvedSnapshot.Execution
	if execution.MaxConcurrency != 4 || execution.InstanceTimeoutSecond != 77 || execution.RetryCount != 0 {
		t.Fatal("runtime settings were not preserved")
	}
	if !strings.Contains(string(body), "custom/org-model") {
		t.Fatal("custom model was not retained")
	}
	if err := filepath.WalkDir(session.config.Home, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(body), "test-selected-key") {
			t.Errorf("transient credential was persisted to %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestBuildRejectsChangedSuiteSelection(t *testing.T) {
	// Given
	session, draft := testSession(t)
	prepared, err := session.Prepare(context.Background(), draft.Basics, func(wizard.Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	draft.Suites = []string{"unprepared-suite"}
	// When
	_, err = session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
	// Then
	if err == nil {
		t.Fatal("changed suite selection reused a previous preparation")
	}
}
