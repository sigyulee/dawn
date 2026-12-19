package platform

import (
	"errors"
	"testing"
)

func TestResolve_auto_uses_selected_daemon_native_platform(t *testing.T) {
	// Given
	target, err := ParseTarget("")
	if err != nil {
		t.Fatalf("parse target: %v", err)
	}

	// When
	policy, err := Resolve(target, "linux/aarch64")

	// Then
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if policy.Requested != TargetAuto || policy.DaemonNative != PlatformLinuxARM64 || policy.Effective != PlatformLinuxARM64 || policy.Mode != ModeNative {
		t.Fatalf("unexpected auto policy: %+v", policy)
	}
}

func TestResolve_explicit_amd64_on_arm64_is_labeled_emulation(t *testing.T) {
	// Given
	target, err := ParseTarget("linux/x86_64")
	if err != nil {
		t.Fatalf("parse target: %v", err)
	}

	// When
	policy, err := Resolve(target, "linux/arm64")

	// Then
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if policy.Requested != Target("linux/amd64") || policy.Effective != PlatformLinuxAMD64 || policy.Mode != ModeEmulation {
		t.Fatalf("explicit emulation not labeled: %+v", policy)
	}
}

func TestParseTarget_rejects_non_linux_or_incomplete_platform(t *testing.T) {
	for _, raw := range []string{"darwin/arm64", "linux", "linux/", "linux/arm64/extra"} {
		if _, err := ParseTarget(raw); err == nil {
			t.Fatalf("accepted invalid target %q", raw)
		}
	}
}

func TestNativeUnavailableError_is_typed_and_actionable(t *testing.T) {
	// Given
	err := &NativeUnavailableError{CaseID: "case", Reference: "repo@sha256:abc", Required: PlatformLinuxARM64, Actual: PlatformLinuxAMD64, Operation: "cache"}

	// When / Then
	if !errors.Is(err, ErrNativeUnavailable) || err.Error() == "" {
		t.Fatalf("typed native error contract lost: %v", err)
	}
}
