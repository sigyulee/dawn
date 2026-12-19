package localexecutor

import (
	"context"
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestDigestArchiveTag_separates_platforms(t *testing.T) {
	// Given / When
	arm, armOK := digestArchiveTagForPlatform(preparationTestDigest, platform.PlatformLinuxARM64)
	amd, amdOK := digestArchiveTagForPlatform(preparationTestDigest, platform.PlatformLinuxAMD64)

	// Then
	if !armOK || !amdOK || arm == amd || !strings.Contains(arm, "linux-arm64") || !strings.Contains(amd, "linux-amd64") {
		t.Fatalf("platform cache tags collide: arm=%q amd=%q", arm, amd)
	}
}

const preparationTestDigest = "example@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestPrepareImagesDigestArchiveIncludesRepositoryTag(t *testing.T) {
	// Given
	cfg := preparationConfig(t)
	docker := &preparationDockerFake{images: map[string]bool{preparationTestDigest: true}}
	// When
	_, err := prepareImages(context.Background(), cfg, []runbundle.Case{{Image: preparationTestDigest}}, nil, docker)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range docker.calls {
		if call[0] == "save" {
			if call[3] != "example:dawn-cache-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-linux-arm64" {
				t.Fatalf("archive loses repository association: %v", call)
			}
			return
		}
	}
	t.Fatal("archive was not saved")
}

func TestPrepareImagesNeverOverwritesConflictingCacheTag(t *testing.T) {
	// Given an unrelated pre-existing tag at the cache name.
	cfg := preparationConfig(t)
	tag, _ := digestArchiveTagForPlatform(preparationTestDigest, platform.PlatformLinuxARM64)
	docker := &preparationDockerFake{images: map[string]bool{preparationTestDigest: true, tag: true}, imageIDs: map[string]string{preparationTestDigest: "sha256:expected", tag: "sha256:unrelated"}}
	// When
	_, err := prepareImages(context.Background(), cfg, []runbundle.Case{{Image: preparationTestDigest}}, nil, docker)
	// Then
	if err == nil || countPreparationCalls(docker, "tag") != 0 || countPreparationCalls(docker, "save") != 0 {
		t.Fatalf("conflicting tag was modified: error=%v calls=%v", err, docker.calls)
	}
}
