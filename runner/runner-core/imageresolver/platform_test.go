package imageresolver

import (
	"testing"

	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestBuildKey_separates_effective_platforms(t *testing.T) {
	// Given
	build := &runbundle.CaseImageBuild{DockerfileRelPath: "Dockerfile"}
	build.Context.ArchiveTGZSHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	arm := ResolveInput{ImageBuild: build, TargetPlatform: platform.PlatformLinuxARM64}
	amd := ResolveInput{ImageBuild: build, TargetPlatform: platform.PlatformLinuxAMD64}

	// When
	armKey := BuildKey(arm)
	amdKey := BuildKey(amd)

	// Then
	if armKey == amdKey || armKey == "" || amdKey == "" {
		t.Fatalf("platforms share build cache key: arm=%q amd=%q", armKey, amdKey)
	}
}
