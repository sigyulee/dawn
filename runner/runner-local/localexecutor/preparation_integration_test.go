package localexecutor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestResolveRealPreparedImage_rejects_same_platform_digest_contradiction(t *testing.T) {
	// Given
	base := os.Getenv("DAWN_TEST_IMAGE_DIGEST")
	if base == "" {
		t.Skip("set DAWN_TEST_IMAGE_DIGEST to an available repository@sha256 digest for Docker integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	docker, err := newLocalDockerImageResolver("docker")
	if err != nil {
		t.Fatal(err)
	}
	identity, err := inspectImageIdentity(ctx, docker, base)
	if err != nil {
		t.Fatalf("inspect cached image: %v", err)
	}
	actualPlatform, err := identity.Platform()
	if err != nil {
		t.Fatalf("parse cached image platform: %v", err)
	}
	repository := imageRepository(base)
	contradictingDigest := repository + "@sha256:" + strings.Repeat("0", 64)
	input := imageresolver.ResolveInput{
		CaseID:                      "real-digest-contradiction",
		Image:                       base,
		PreparedImageID:             identity.ID,
		ExpectedResolvedImageDigest: contradictingDigest,
		TargetPlatform:              actualPlatform,
	}

	// When
	resolved, err := docker.Resolve(ctx, input)

	// Then
	var mismatch *imageresolver.ImageIdentityMismatchError
	if resolved != "" || !errors.As(err, &mismatch) || !errors.Is(err, imageresolver.ErrImageIdentityMismatch) {
		t.Fatalf("real same-platform digest contradiction was accepted: resolved=%q err=%T %v", resolved, err, err)
	}
	t.Logf("prepared_id=%s actual_repo_digests=%v expected=%s platform=%s", identity.ID, identity.RepoDigests, contradictingDigest, actualPlatform)
}

func TestExecutorArchiveResolutionReal_rejects_dual_identity_conflict(t *testing.T) {
	// Given two already-cached images on the same platform. The source and
	// expected digest identify one image; PreparedImageID identifies the other.
	runtimeReference := os.Getenv("DAWN_TEST_RUNTIME_IMAGE")
	expectedDigest := os.Getenv("DAWN_TEST_IMAGE_DIGEST")
	preparedReference := os.Getenv("DAWN_TEST_PREPARED_IMAGE_ID")
	if runtimeReference == "" || expectedDigest == "" || preparedReference == "" {
		t.Skip("set DAWN_TEST_RUNTIME_IMAGE, DAWN_TEST_IMAGE_DIGEST, and DAWN_TEST_PREPARED_IMAGE_ID to locally cached image identities")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	docker, err := newLocalDockerImageResolver("docker")
	if err != nil {
		t.Fatal(err)
	}
	runtimeIdentity, err := inspectImageIdentity(ctx, docker, runtimeReference)
	if err != nil {
		t.Fatalf("inspect runtime image: %v", err)
	}
	expectedIdentity, err := inspectImageIdentity(ctx, docker, expectedDigest)
	if err != nil {
		t.Fatalf("inspect expected digest: %v", err)
	}
	preparedIdentity, err := inspectImageIdentity(ctx, docker, preparedReference)
	if err != nil {
		t.Fatalf("inspect prepared image: %v", err)
	}
	actualPlatform, err := runtimeIdentity.Platform()
	if err != nil {
		t.Fatal(err)
	}
	preparedPlatform, err := preparedIdentity.Platform()
	if err != nil {
		t.Fatal(err)
	}
	if runtimeIdentity.ID != expectedIdentity.ID || runtimeIdentity.ID == preparedIdentity.ID || actualPlatform != preparedPlatform {
		t.Fatalf("fixture must provide expected->runtime and distinct same-platform prepared identity: runtime=%+v expected=%+v prepared=%+v", runtimeIdentity, expectedIdentity, preparedIdentity)
	}
	executor := &Executor{imageResolver: docker, imageArchiveDir: t.TempDir(), scratchRoot: t.TempDir()}
	policy := platform.Policy{Requested: platform.TargetAuto, DaemonNative: actualPlatform, Effective: actualPlatform, Mode: platform.ModeNative}
	item := runbundle.Case{
		CaseID:              "real-dual-identity-conflict",
		Image:               runtimeReference,
		PreparedImageID:     preparedIdentity.ID,
		ResolvedImageDigest: expectedDigest,
		ImagePlatform:       actualPlatform,
	}

	// When
	resolved, err := executor.resolveCaseImageWithPolicy(ctx, item, nil, policy)

	// Then
	var mismatch *imageresolver.ImageIdentityMismatchError
	if resolved != "" || !errors.As(err, &mismatch) || !errors.Is(err, imageresolver.ErrImageIdentityMismatch) {
		t.Fatalf("real archive path accepted conflicting identities: resolved=%q err=%T %v", resolved, err, err)
	}
	t.Logf("runtime_id=%s expected_id=%s prepared_id=%s platform=%s", runtimeIdentity.ID, expectedIdentity.ID, preparedIdentity.ID, actualPlatform)
}

// This opt-in test uses a pre-pulled digest and removes only the unique tag it
// creates. The base image and all other daemon images remain intact.
func TestPrepareImagesRealDigestArchive(t *testing.T) {
	base := os.Getenv("DAWN_TEST_IMAGE_DIGEST")
	if base == "" {
		t.Skip("set DAWN_TEST_IMAGE_DIGEST to an available repository@sha256 digest for Docker integration")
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
	policy, err := resolveDockerPlatformPolicy(ctx, platform.TargetAuto, docker)
	if err != nil {
		t.Fatal(err)
	}
	_, digest, ok := strings.Cut(base, "@")
	if !ok {
		t.Fatal("test requires a repository digest")
	}
	repository := fmt.Sprintf("dawn-prepare-test-%d", time.Now().UnixNano())
	tag, reference := repository+":cache", repository+"@"+digest
	archiveTag, _ := digestArchiveTagForPlatform(reference, policy.Effective)
	if _, err := docker.runDocker(ctx, "tag", base, tag); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		for _, ref := range []string{tag, archiveTag, reference} {
			if _, err := docker.runDocker(cleanup, "image", "rm", ref); err != nil && !isDockerImageNotFound(err) {
				t.Errorf("remove own test reference %q: %v", ref, err)
			}
		}
	})
	cfg := ImagePrepareConfig{DockerContext: docker.dockerContext, ScratchRoot: t.TempDir(), ArchiveDir: archiveDir}
	cases := []runbundle.Case{{CaseID: "digest-cache-smoke", Image: reference}}
	progress := func(item ImageProgress) { t.Logf("%s: %s", item.Stage, item.Message) }
	// Given a real image under a disposable repository alias.
	first, err := PrepareImages(ctx, cfg, cases, progress)
	if err != nil {
		t.Fatal(err)
	}
	if first[0].PreparedImageID == "" || first[0].ResolvedImageDigest != reference || first[0].ImagePlatform != policy.Effective || first[0].TargetPlatform != platform.TargetAuto {
		t.Fatalf("prepared digest metadata mismatch: %+v", first[0])
	}
	t.Logf("prepared: requested=%s effective=%s id=%s digest=%s", first[0].TargetPlatform, first[0].ImagePlatform, first[0].PreparedImageID, first[0].ResolvedImageDigest)
	t.Logf("archive: %s", imageArchivePathForPlatform(archiveDir, reference, policy.Effective))
	if _, err := docker.runDocker(ctx, "image", "rm", tag); err != nil {
		t.Fatal(err)
	}
	if _, err := docker.runDocker(ctx, "image", "rm", archiveTag); err != nil {
		t.Fatal(err)
	}
	if exists, err := docker.imageExists(ctx, reference); err != nil || exists {
		t.Fatalf("test alias was not isolated/removed: exists=%v err=%v", exists, err)
	}
	// When preparation must restore that exact digest alias from its saved tar.
	got, err := PrepareImages(ctx, cfg, cases, progress)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Image != reference {
		t.Fatalf("digest changed: %q", got[0].Image)
	}
	if got[0].PreparedImageID != first[0].PreparedImageID || got[0].ResolvedImageDigest != reference || got[0].ImagePlatform != policy.Effective {
		t.Fatalf("restored digest identity mismatch: first=%+v restored=%+v", first[0], got[0])
	}
	if exists, err := docker.imageExists(ctx, base); err != nil || !exists {
		t.Fatalf("base image changed: exists=%v err=%v", exists, err)
	}
	entries, err := filepath.Glob(filepath.Join(cfg.ScratchRoot, "dawn-image-*"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary archives remain: %v %v", entries, err)
	}
}
