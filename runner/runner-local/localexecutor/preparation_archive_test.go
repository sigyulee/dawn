package localexecutor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestImageArchivePath_separates_effective_platforms(t *testing.T) {
	// Given / When
	arm := imageArchivePathForPlatform("/cache", "example:v1", platform.PlatformLinuxARM64)
	amd := imageArchivePathForPlatform("/cache", "example:v1", platform.PlatformLinuxAMD64)

	// Then
	if arm == amd || filepath.Dir(arm) != "/cache" || filepath.Dir(amd) != "/cache" {
		t.Fatalf("platform archive collision: arm=%q amd=%q", arm, amd)
	}
}

func preparationConfig(t *testing.T) ImagePrepareConfig {
	t.Helper()
	return ImagePrepareConfig{ScratchRoot: t.TempDir(), ArchiveDir: t.TempDir()}
}

func countPreparationCalls(fake *preparationDockerFake, command string) int {
	count := 0
	for _, call := range fake.calls {
		if call[0] == command {
			count++
		}
	}
	return count
}

func TestPrepareImagesLoadsAndVerifiesArchiveWithoutPull(t *testing.T) {
	// Given
	cfg := preparationConfig(t)
	archive := imageArchivePathForPlatform(cfg.ArchiveDir, "cached:v1", platform.PlatformLinuxARM64)
	if err := os.WriteFile(archive, []byte("cached archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	docker := &preparationDockerFake{images: map[string]bool{}, loadImage: "cached:v1"}
	// When
	_, err := prepareImages(context.Background(), cfg, []runbundle.Case{{Image: "cached:v1"}}, nil, docker)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	if countPreparationCalls(docker, "load") != 1 || countPreparationCalls(docker, "pull") != 0 || countPreparationCalls(docker, "save") != 0 {
		t.Fatalf("cache calls = %v", docker.calls)
	}
}

func TestPrepareImagesRejectsArchiveWithWrongImage(t *testing.T) {
	// Given
	cfg := preparationConfig(t)
	archive := imageArchivePathForPlatform(cfg.ArchiveDir, "expected", platform.PlatformLinuxARM64)
	if err := os.WriteFile(archive, []byte("wrong image archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	docker := &preparationDockerFake{images: map[string]bool{}, loadImage: "wrong"}
	// When
	_, err := prepareImages(context.Background(), cfg, []runbundle.Case{{Image: "expected"}}, nil, docker)
	// Then
	if err == nil || countPreparationCalls(docker, "run") != 0 {
		t.Fatalf("accepted wrong archive: err=%v calls=%v", err, docker.calls)
	}
	if _, err := os.Stat(archive); err != nil {
		t.Fatalf("existing archive removed: %v", err)
	}
}

func TestPrepareImages_rejects_wrong_platform_archive_after_load(t *testing.T) {
	// Given
	cfg := preparationConfig(t)
	cfg.TargetPlatform = platform.TargetAuto
	reference := "cached-arm:v1"
	archive := imageArchivePathForPlatform(cfg.ArchiveDir, reference, platform.PlatformLinuxARM64)
	if err := os.WriteFile(archive, []byte("amd64 archive"), 0o600); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	docker := &preparationDockerFake{images: map[string]bool{}, loadImage: reference, platforms: map[string]string{reference: "linux/amd64"}}

	// When
	_, err := prepareImages(context.Background(), cfg, []runbundle.Case{{CaseID: "wrong-archive", Image: reference}}, nil, docker)

	// Then
	var nativeErr *platform.NativeUnavailableError
	if !errors.As(err, &nativeErr) || nativeErr.Operation != "archive" || countPreparationCalls(docker, "run") != 0 {
		t.Fatalf("wrong-platform archive accepted: err=%T %v calls=%v", err, err, docker.calls)
	}
}

func TestPrepareImagesPublishesArchiveAndClearsOwnTemporaryFile(t *testing.T) {
	// Given
	cfg := preparationConfig(t)
	docker := &preparationDockerFake{images: map[string]bool{"cached:v1": true}}
	// When
	_, err := prepareImages(context.Background(), cfg, []runbundle.Case{{Image: "cached:v1"}}, nil, docker)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(imageArchivePathForPlatform(cfg.ArchiveDir, "cached:v1", platform.PlatformLinuxARM64))
	if err != nil || info.Size() == 0 {
		t.Fatalf("published archive: info=%v err=%v", info, err)
	}
	entries, err := os.ReadDir(cfg.ScratchRoot)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files remain: %v, %v", entries, err)
	}
}

func TestPrepareImagesFailedSaveNeverPublishesPartialArchive(t *testing.T) {
	// Given
	cfg := preparationConfig(t)
	failure := errors.New("disk write failed")
	docker := &preparationDockerFake{images: map[string]bool{"cached:v1": true}, saveError: failure}
	// When
	_, err := prepareImages(context.Background(), cfg, []runbundle.Case{{Image: "cached:v1"}}, nil, docker)
	// Then
	if !errors.Is(err, failure) {
		t.Fatalf("save failure = %v", err)
	}
	entries, readErr := os.ReadDir(cfg.ArchiveDir)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("partial archive published: %v %v", entries, readErr)
	}
	entries, readErr = os.ReadDir(cfg.ScratchRoot)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("own temporary file leaked: %v %v", entries, readErr)
	}
}

func TestPublishImageArchiveCancellationPreservesSource(t *testing.T) {
	// Given
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source"), filepath.Join(dir, "target")
	if err := os.WriteFile(source, []byte("complete archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// When
	err := publishImageArchive(ctx, source, target)
	// Then
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("target created: %v", err)
	}
}
