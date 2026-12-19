package localexecutor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/testassets"
)

func TestPrepareImagesRealBuildArchive(t *testing.T) {
	base := os.Getenv("DAWN_TEST_IMAGE_DIGEST")
	if base == "" {
		t.Skip("set DAWN_TEST_IMAGE_DIGEST for Docker build/archive integration")
	}
	archiveDir := os.Getenv("DAWN_TEST_IMAGE_ARCHIVES")
	if archiveDir == "" {
		archiveDir = t.TempDir()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	docker, err := newLocalDockerImageResolver("docker")
	if err != nil {
		t.Fatal(err)
	}
	docker.dockerContext = os.Getenv("DAWN_TEST_DOCKER_CONTEXT")
	buildDir := t.TempDir()
	dockerfile := fmt.Sprintf("FROM %s\nLABEL dawn.prepare_test=\"%d\"\n", base, time.Now().UnixNano())
	if err := os.WriteFile(filepath.Join(buildDir, "Dockerfile"), []byte(dockerfile), 0o600); err != nil {
		t.Fatal(err)
	}
	assets, err := testassets.PackDir(buildDir)
	if err != nil {
		t.Fatal(err)
	}
	item := runbundle.Case{CaseID: "build-cache-smoke", ImageBuild: &runbundle.CaseImageBuild{Context: assets, DockerfileRelPath: "Dockerfile"}}
	policy, err := resolveDockerPlatformPolicy(ctx, platform.TargetAuto, docker)
	if err != nil {
		t.Fatal(err)
	}
	input := resolveInputFromCase(item)
	input.TargetPlatform = policy.Effective
	tag := buildTagFromBuildKey(imageresolver.BuildKey(input))
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, err := docker.runDocker(cleanup, "image", "rm", tag); err != nil && !isDockerImageNotFound(err) {
			t.Error(err)
		}
	})
	cfg := ImagePrepareConfig{DockerContext: docker.dockerContext, ScratchRoot: t.TempDir(), ArchiveDir: archiveDir}
	progress := func(item ImageProgress) { t.Logf("%s: %s", item.Stage, item.Message) }
	// Given a unique build recipe that has been built, archived, and removed locally.
	first, err := PrepareImages(ctx, cfg, []runbundle.Case{item}, progress)
	if err != nil {
		t.Fatal(err)
	}
	if first[0].Image != "" || first[0].ImageBuild == nil {
		t.Fatal("build recipe was replaced by machine-local image ID")
	}
	if first[0].PreparedImageID == "" || first[0].ResolvedImageDigest == "" || first[0].ImagePlatform != policy.Effective || first[0].TargetPlatform != platform.TargetAuto {
		t.Fatalf("prepared build metadata mismatch: %+v", first[0])
	}
	t.Logf("prepared: requested=%s effective=%s id=%s digest=%s", first[0].TargetPlatform, first[0].ImagePlatform, first[0].PreparedImageID, first[0].ResolvedImageDigest)
	if _, err := docker.runDocker(ctx, "image", "rm", tag); err != nil {
		t.Fatal(err)
	}
	t.Logf("archive: %s", imageArchivePathForPlatform(archiveDir, tag, policy.Effective))
	// When the original recipe is prepared on the same daemon without its built tag.
	second, err := PrepareImages(ctx, cfg, []runbundle.Case{item}, progress)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if second[0].Image != "" || second[0].ImageBuild == nil {
		t.Fatal("archive restore changed the build recipe")
	}
	if second[0].PreparedImageID != first[0].PreparedImageID || second[0].ImagePlatform != policy.Effective {
		t.Fatalf("archive restore identity mismatch: first=%+v second=%+v", first[0], second[0])
	}
	if exists, err := docker.imageExists(ctx, base); err != nil || !exists {
		t.Fatalf("base image changed: exists=%v err=%v", exists, err)
	}
}
