package localexecutor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

type failingPlatformResolver struct{ err error }

func (r failingPlatformResolver) Resolve(context.Context, imageresolver.ResolveInput) (string, error) {
	return "", r.err
}

func TestStartContainer_labels_explicit_emulation_and_pins_platform_without_pull(t *testing.T) {
	// Given
	commandLog := filepath.Join(t.TempDir(), "docker.log")
	docker := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
printf '%%s\n' "$*" >> %q
case "$1" in
  run)
    previous=""
    for argument in "$@"; do
      if [ "$previous" = "--cidfile" ]; then printf container-id > "$argument"; fi
      previous="$argument"
    done
    ;;
  port) printf '127.0.0.1:32000\n' ;;
  *) exit 1 ;;
esac
`, commandLog))
	executor := &Executor{dockerBinary: docker, containerPort: 8080}
	policy := platform.Policy{Requested: platform.Target(platform.PlatformLinuxAMD64), DaemonNative: platform.PlatformLinuxARM64, Effective: platform.PlatformLinuxAMD64, Mode: platform.ModeEmulation}

	// When
	_, _, err := executor.startContainer(context.Background(), platformImageID, nil, nil, nil, true, containerIdentity{RunID: "run", InstanceID: "instance", Suite: "suite", Platform: policy})

	// Then
	if err != nil {
		t.Fatalf("start container: %v", err)
	}
	body, err := os.ReadFile(commandLog)
	if err != nil {
		t.Fatalf("read docker log: %v", err)
	}
	command := string(body)
	for _, expected := range []string{"--platform linux/amd64", "--pull never", "dawn.requested_platform=linux/amd64", "dawn.effective_platform=linux/amd64", "dawn.platform_mode=emulation"} {
		if !strings.Contains(command, expected) {
			t.Fatalf("runtime platform option/label %q missing: %s", expected, command)
		}
	}
}

func TestResolveInputFromCase_carries_prepared_identity_and_effective_platform(t *testing.T) {
	// Given
	item := runbundle.Case{Image: platformIndexRef, PreparedImageID: platformImageID, ResolvedImageDigest: platformChildRef, ImagePlatform: platform.PlatformLinuxARM64}

	// When
	input := resolveInputFromCase(item)

	// Then
	if input.Image != platformIndexRef || input.PreparedImageID != platformImageID || input.ExpectedResolvedImageDigest != platformChildRef || input.TargetPlatform != platform.PlatformLinuxARM64 {
		t.Fatalf("runtime image identity lost: %+v", input)
	}
}

func TestNew_rejects_invalid_target_platform(t *testing.T) {
	// Given / When
	_, err := New(Config{AgentServerBinary: "/bin/sh", TargetPlatform: "darwin/arm64"})

	// Then
	if err == nil || !strings.Contains(err.Error(), "target platform") {
		t.Fatalf("invalid target platform accepted: %v", err)
	}
}

func TestResolveCaseImageWithPolicy_reports_native_unavailable_at_runtime(t *testing.T) {
	// Given
	mismatch := &platform.MismatchError{CaseID: "native", Reference: platformImageID, Expected: platform.PlatformLinuxARM64, Actual: platform.PlatformLinuxAMD64, Source: "runtime cache"}
	executor := &Executor{imageResolver: failingPlatformResolver{err: mismatch}}
	policy := platform.Policy{Requested: platform.TargetAuto, DaemonNative: platform.PlatformLinuxARM64, Effective: platform.PlatformLinuxARM64, Mode: platform.ModeNative}

	// When
	_, err := executor.resolveCaseImageWithPolicy(context.Background(), runbundle.Case{CaseID: "native", Image: platformImageID, ImagePlatform: platform.PlatformLinuxARM64}, nil, policy)

	// Then
	var unavailable *platform.NativeUnavailableError
	if !errors.As(err, &unavailable) || !errors.Is(err, platform.ErrNativeUnavailable) || !errors.Is(err, platform.ErrPlatformMismatch) {
		t.Fatalf("runtime mismatch was not surfaced as native-unavailable with its cause: %T %v", err, err)
	}
}

func TestMergeTargetPlatform_accepts_auto_and_explicit_same_effective_platform(t *testing.T) {
	for _, test := range []struct {
		config platform.Target
		bundle platform.Target
	}{
		{config: platform.TargetAuto, bundle: platform.Target(platform.PlatformLinuxARM64)},
		{config: platform.Target(platform.PlatformLinuxARM64), bundle: platform.TargetAuto},
		{config: platform.Target(platform.PlatformLinuxARM64), bundle: platform.Target(platform.PlatformLinuxARM64)},
	} {
		got, err := mergeTargetPlatform(test.config, test.bundle)
		if err != nil || got != platform.Target(platform.PlatformLinuxARM64) {
			t.Fatalf("merge config=%q bundle=%q: got=%q err=%v", test.config, test.bundle, got, err)
		}
	}
}
