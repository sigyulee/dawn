package runbundle

import (
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/platform"
)

func TestValidate_accepts_prepared_native_image_metadata(t *testing.T) {
	// Given
	bundle := validBundle()
	bundle.ResolvedSnapshot.Execution.TargetPlatform = platform.TargetAuto
	item := &bundle.ResolvedSnapshot.Cases[0]
	item.PreparedImageID = "sha256:" + strings.Repeat("a", 64)
	item.ResolvedImageDigest = "ghcr.io/acme/repo@sha256:" + strings.Repeat("b", 64)
	item.TargetPlatform = platform.TargetAuto
	item.ImagePlatform = platform.PlatformLinuxARM64

	// When
	err := Validate(bundle)

	// Then
	if err != nil {
		t.Fatalf("valid platform metadata rejected: %v", err)
	}
}

func TestValidate_rejects_invalid_or_incomplete_platform_metadata(t *testing.T) {
	for _, mutate := range []func(*Bundle){
		func(bundle *Bundle) { bundle.ResolvedSnapshot.Execution.TargetPlatform = "darwin/arm64" },
		func(bundle *Bundle) { bundle.ResolvedSnapshot.Cases[0].ImagePlatform = "linux/s390x" },
		func(bundle *Bundle) { bundle.ResolvedSnapshot.Cases[0].PreparedImageID = "sha256:short" },
		func(bundle *Bundle) {
			bundle.ResolvedSnapshot.Cases[0].PreparedImageID = "sha256:" + strings.Repeat("a", 64)
		},
	} {
		bundle := validBundle()
		mutate(&bundle)
		if err := Validate(bundle); err == nil {
			t.Fatalf("accepted invalid platform metadata: %+v", bundle.ResolvedSnapshot.Cases[0])
		}
	}
}
