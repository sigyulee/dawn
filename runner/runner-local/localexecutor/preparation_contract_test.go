package localexecutor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/testfixture"
)

func TestPrepareImagesKeepsBuildRecipeAndDeduplicatesBuild(t *testing.T) {
	// Given
	build := &runbundle.CaseImageBuild{Context: testfixture.MinimalTestAssets(), DockerfileRelPath: "Dockerfile"}
	cases := []runbundle.Case{{CaseID: "suite-a/one", OriginalCaseID: "one", ImageBuild: build}, {CaseID: "suite-b/one", OriginalCaseID: "one", ImageBuild: build}}
	docker := &preparationDockerFake{images: map[string]bool{}}
	// When
	got, err := prepareImages(context.Background(), ImagePrepareConfig{}, cases, nil, docker)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if docker.builds != 1 || len(got) != 2 || got[0].ImageBuild != build || got[1].ImageBuild != build || got[0].PreparedImageID == "" || got[0].ImagePlatform == "" {
		t.Fatalf("builds=%d cases=%+v", docker.builds, got)
	}
}

func TestPrepareImagesSmokeFailurePreventsReadiness(t *testing.T) {
	// Given
	failure := errors.New("daemon failed to start container")
	docker := &preparationDockerFake{images: map[string]bool{"present": true}, smokeError: failure}
	var stages []string
	// When
	got, err := prepareImages(context.Background(), ImagePrepareConfig{}, []runbundle.Case{{Image: "present"}}, func(progress ImageProgress) { stages = append(stages, progress.Stage) }, docker)
	// Then
	if !errors.Is(err, failure) || got != nil {
		t.Fatalf("smoke failure got=%v err=%v", got, err)
	}
	for _, stage := range stages {
		if stage == "ready" {
			t.Fatal("reported ready after failed smoke")
		}
	}
	if stages[len(stages)-1] != "error" {
		t.Fatalf("no actionable failure progress: %v", stages)
	}
}

func TestPrepareImagesUsesSelectedDockerContextForEveryCommand(t *testing.T) {
	// Given an executable Docker boundary that rejects context mismatch.
	log := filepath.Join(t.TempDir(), "commands")
	binary := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
if [ "$1" != "--context" ] || [ "$2" != "selected-engine" ]; then exit 42; fi
shift 2
printf '%%s\n' "$*" >> %q
case "$1" in
 info) printf 'linux/aarch64\n' ;;
 image) printf '{"ID":"sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee","Os":"linux","Architecture":"arm64","RepoDigests":[]}' ;;
 run) exit 0 ;;
 *) exit 43 ;;
esac
`, log))
	// When
	_, err := PrepareImages(context.Background(), ImagePrepareConfig{DockerBinary: binary, DockerContext: "selected-engine"}, []runbundle.Case{{Image: "present"}}, nil)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("Docker boundary was not invoked")
	}
}

func TestPublishImageArchiveAcrossConfiguredStorage(t *testing.T) {
	// Given separate system scratch and workspace storage; these can be different volumes.
	source := filepath.Join(t.TempDir(), "saved.tar")
	destDir, err := os.MkdirTemp(".", ".dawn-archive-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(destDir); err != nil {
			t.Error(err)
		}
	})
	target := filepath.Join(destDir, "cached.tar")
	if err := os.WriteFile(source, []byte("complete archive bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	// When
	err = publishImageArchive(context.Background(), source, target)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "complete archive bytes" {
		t.Fatalf("published content=%q err=%v", content, err)
	}
	entries, err := os.ReadDir(destDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("staging file leaked: %v %v", entries, err)
	}
}
