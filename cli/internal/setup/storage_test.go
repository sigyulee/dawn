package setup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func TestPreparationUsesSelectedStorageAndDockerContext(t *testing.T) {
	// Given
	session, draft := testSession(t)
	root := t.TempDir()
	draft.OutputRoot = filepath.Join(root, "output")
	draft.CacheRoot = filepath.Join(root, "suite-cache")
	draft.ScratchRoot = filepath.Join(root, "scratch")
	draft.ImageArchiveDir = filepath.Join(root, "archives")
	draft.VolumeRoot = ""
	draft.DockerContext = "chosen-context"
	argsPath := filepath.Join(root, "docker-args")
	t.Setenv("DAWN_TEST_DOCKER_ARGS", argsPath)
	writeFixture(t, session.config.DockerBinary, "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DAWN_TEST_DOCKER_ARGS\"\nprintf '27.0\\n/var/lib/docker\\n'\n", 0700)
	var imageConfig localexecutor.ImagePrepareConfig
	session.config.PrepareImages = func(_ context.Context, cfg localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		imageConfig = cfg
		return cases, nil
	}
	// When
	_, err := session.Prepare(context.Background(), draft.Basics, func(wizard.Progress) {})
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if imageConfig.ScratchRoot != draft.ScratchRoot || imageConfig.ArchiveDir != draft.ImageArchiveDir || imageConfig.DockerContext != "chosen-context" {
		t.Fatal("selected image preparation paths were ignored")
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(args), "--context\nchosen-context\ninfo\n") {
		t.Fatal("Docker probe did not use selected context")
	}
	for _, path := range []string{draft.OutputRoot, draft.CacheRoot, draft.ScratchRoot, draft.ImageArchiveDir} {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Fatalf("selected directory was not created: %s", path)
		}
	}
	if _, err := os.Stat(filepath.Join(session.config.Home, "runs")); !os.IsNotExist(err) {
		t.Fatal("unselected default output directory was created")
	}
}

func TestPreparationRejectsExcessiveConcurrencyBeforeDocker(t *testing.T) {
	session, draft := testSession(t)
	draft.Concurrency = 1000000
	session.config.DockerBinary = "/missing-docker-should-not-run"
	_, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err == nil || !strings.Contains(err.Error(), "concurrent") {
		t.Fatalf("unbounded concurrency reached preparation: %v", err)
	}
}
