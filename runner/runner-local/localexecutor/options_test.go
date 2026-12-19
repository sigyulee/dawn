package localexecutor

import (
	"context"
	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerCommandKeepsSelectedKeyOutOfArguments(t *testing.T) {
	e := &Executor{dockerBinary: "docker", dockerContext: "chosen-engine", env: map[string]string{"OPENAI_API_KEY": "test-secret-123"}}
	cmd := e.dockerCommand(context.Background(), []string{"run", "-e", "OPENAI_API_KEY", "image"})
	if strings.Contains(strings.Join(cmd.Args, " "), "test-secret-123") {
		t.Fatal("key exposed in process arguments")
	}
	if cmd.Args[1] != "--context" || cmd.Args[2] != "chosen-engine" {
		t.Fatal("wrong Docker engine")
	}
	if !strings.Contains(strings.Join(cmd.Env, "\n"), "OPENAI_API_KEY=test-secret-123") {
		t.Fatal("selected key not passed privately")
	}
}

func TestOutputTailBoundsDockerLogMemory(t *testing.T) {
	tail := &outputTail{limit: 5}
	if n, err := tail.Write([]byte("abcdefgh")); n != 8 || err != nil {
		t.Fatalf("write: %d %v", n, err)
	}
	if tail.String() != "defgh" {
		t.Fatalf("tail=%q", tail.String())
	}
	if _, err := tail.Write([]byte("ij")); err != nil {
		t.Fatal(err)
	}
	if tail.String() != "fghij" {
		t.Fatalf("tail=%q", tail.String())
	}
}

func TestDockerMountEscapesCommaInHostPath(t *testing.T) {
	value := dockerBind("/tmp/with,comma", "/cache")
	if !strings.Contains(value, `"source=/tmp/with,comma"`) {
		t.Fatalf("unescaped mount: %s", value)
	}
}

type runtimePreparationFake struct{ *preparationDockerFake }

func (f runtimePreparationFake) Resolve(ctx context.Context, in imageresolver.ResolveInput) (string, error) {
	return in.Image, nil
}

func TestExecutorUsesRequestedImageArchive(t *testing.T) {
	archive := t.TempDir()
	if err := os.WriteFile(imageArchivePathForPlatform(archive, "fixture-image", platform.PlatformLinuxARM64), []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	docker := &preparationDockerFake{images: map[string]bool{}, loadImage: "fixture-image"}
	e := &Executor{imageResolver: runtimePreparationFake{docker}, imageArchiveDir: archive, scratchRoot: t.TempDir()}
	policy := platform.Policy{Requested: platform.TargetAuto, DaemonNative: platform.PlatformLinuxARM64, Effective: platform.PlatformLinuxARM64, Mode: platform.ModeNative}
	if _, err := e.resolveCaseImageWithPolicy(context.Background(), runbundle.Case{Image: "fixture-image", ImagePlatform: platform.PlatformLinuxARM64}, nil, policy); err != nil {
		t.Fatal(err)
	}
	if countPreparationCalls(docker, "load") != 1 || countPreparationCalls(docker, "pull") != 0 || countPreparationCalls(docker, "run") != 0 {
		t.Fatalf("archive option ignored or redundant smoke: %v", docker.calls)
	}
}

func TestExecutorArchiveResolution_rejects_locally_known_prepared_and_expected_identity_conflict(t *testing.T) {
	// Given
	preparedID := "sha256:" + strings.Repeat("a", 64)
	resolvedID := "sha256:" + strings.Repeat("d", 64)
	source := "example.test/runtime:mutable"
	expected := "example.test/runtime@sha256:" + strings.Repeat("c", 64)
	docker := &preparationDockerFake{
		images:   map[string]bool{source: true, preparedID: true, expected: true},
		imageIDs: map[string]string{source: resolvedID, preparedID: preparedID, expected: resolvedID},
	}
	e := &Executor{imageResolver: runtimePreparationFake{docker}, imageArchiveDir: t.TempDir(), scratchRoot: t.TempDir()}
	policy := platform.Policy{Requested: platform.TargetAuto, DaemonNative: platform.PlatformLinuxARM64, Effective: platform.PlatformLinuxARM64, Mode: platform.ModeNative}
	item := runbundle.Case{
		CaseID:              "dual-identity-conflict",
		Image:               source,
		PreparedImageID:     preparedID,
		ResolvedImageDigest: expected,
		ImagePlatform:       platform.PlatformLinuxARM64,
	}

	// When
	resolved, err := e.resolveCaseImageWithPolicy(context.Background(), item, nil, policy)

	// Then
	var mismatch *imageresolver.ImageIdentityMismatchError
	if resolved != "" || !errors.As(err, &mismatch) || !errors.Is(err, imageresolver.ErrImageIdentityMismatch) {
		t.Fatalf("archive path accepted conflicting prepared and expected identities: resolved=%q err=%T %v", resolved, err, err)
	}
}

func TestExecutorArchiveResolution_accepts_index_and_prepared_ID_for_same_child(t *testing.T) {
	// Given
	childID := "sha256:" + strings.Repeat("a", 64)
	source := "example.test/runtime:stable"
	index := "example.test/runtime@sha256:" + strings.Repeat("c", 64)
	docker := &preparationDockerFake{
		images:   map[string]bool{source: true, childID: true, index: true},
		imageIDs: map[string]string{source: childID, childID: childID, index: childID},
	}
	e := &Executor{imageResolver: runtimePreparationFake{docker}, imageArchiveDir: t.TempDir(), scratchRoot: t.TempDir()}
	policy := platform.Policy{Requested: platform.TargetAuto, DaemonNative: platform.PlatformLinuxARM64, Effective: platform.PlatformLinuxARM64, Mode: platform.ModeNative}
	item := runbundle.Case{
		CaseID:              "same-child",
		Image:               source,
		PreparedImageID:     childID,
		ResolvedImageDigest: index,
		ImagePlatform:       platform.PlatformLinuxARM64,
	}

	// When
	resolved, err := e.resolveCaseImageWithPolicy(context.Background(), item, nil, policy)

	// Then
	if err != nil || resolved != childID {
		t.Fatalf("archive path rejected equivalent prepared ID and index: resolved=%q err=%v", resolved, err)
	}
}

func TestExecutorCreatesSelectedStorageDirectories(t *testing.T) {
	root := t.TempDir()
	_, err := New(Config{AgentServerBinary: "/bin/sh", ScratchRoot: filepath.Join(root, "scratch"), VolumeRoot: filepath.Join(root, "volumes"), ImageArchiveDir: filepath.Join(root, "images")})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"scratch", "volumes", "images"} {
		if info, err := os.Stat(filepath.Join(root, name)); err != nil || !info.IsDir() {
			t.Fatalf("selected %s not ready: %v", name, err)
		}
	}
}
