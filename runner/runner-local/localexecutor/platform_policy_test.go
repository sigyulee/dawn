package localexecutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

const (
	platformIndexRef = "example.test/tool@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	platformChildRef = "example.test/tool@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	platformImageID  = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

type platformDockerFake struct {
	daemonRaw string
	present   bool
	identity  imageIdentity
	pullErr   error
	calls     [][]string
}

func (f *platformDockerFake) runDocker(_ context.Context, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	switch args[0] {
	case "info":
		return f.daemonRaw, nil
	case "image":
		if !f.present {
			return "", fmt.Errorf("No such image: %s", args[2])
		}
		body, err := json.Marshal(f.identity)
		return string(body), err
	case "pull":
		if f.pullErr != nil {
			return "", f.pullErr
		}
		f.present = true
		return "pulled", nil
	case "run":
		return "", nil
	default:
		return "", fmt.Errorf("unexpected docker args: %v", args)
	}
}

func (f *platformDockerFake) ResolveWithBuildLog(_ context.Context, _ imageresolver.ResolveInput, _ io.Writer) (string, error) {
	return f.identity.ID, nil
}

func TestResolvePlatformPolicy_uses_selected_daemon_native_architecture(t *testing.T) {
	// Given
	docker := &platformDockerFake{daemonRaw: "linux/aarch64"}

	// When
	policy, err := resolveDockerPlatformPolicy(context.Background(), platform.TargetAuto, docker)

	// Then
	if err != nil {
		t.Fatalf("resolve policy: %v", err)
	}
	if policy.DaemonNative != platform.PlatformLinuxARM64 || policy.Effective != platform.PlatformLinuxARM64 || policy.Mode != platform.ModeNative {
		t.Fatalf("daemon platform not normalized: %+v", policy)
	}
	if len(docker.calls) != 1 || strings.Join(docker.calls[0], " ") != "info --format {{.OSType}}/{{.Architecture}}" {
		t.Fatalf("selected daemon was not queried exactly once: %v", docker.calls)
	}
}

func TestPrepareImagesWithPolicy_pulls_and_smokes_native_platform_then_records_identity(t *testing.T) {
	// Given
	docker := &platformDockerFake{daemonRaw: "linux/aarch64", identity: imageIdentity{ID: platformImageID, OS: "linux", Architecture: "arm64", RepoDigests: []string{platformChildRef}}}
	cases := []runbundle.Case{{CaseID: "native", Image: platformIndexRef}}

	// When
	result, err := prepareImagesWithPolicy(context.Background(), ImagePrepareConfig{TargetPlatform: platform.TargetAuto}, cases, nil, docker)

	// Then
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if result.Platform.Effective != platform.PlatformLinuxARM64 || len(result.Cases) != 1 {
		t.Fatalf("policy/result mismatch: %+v", result)
	}
	prepared := result.Cases[0]
	if prepared.Image != platformIndexRef || prepared.PreparedImageID != platformImageID || prepared.ResolvedImageDigest != platformChildRef || prepared.ImagePlatform != platform.PlatformLinuxARM64 || prepared.TargetPlatform != platform.TargetAuto {
		t.Fatalf("prepared image identity not recorded: %+v", prepared)
	}
	if !containsDockerCall(docker.calls, "pull --platform linux/arm64 "+platformIndexRef) || !containsDockerCall(docker.calls, "run --rm --platform linux/arm64 --pull never --entrypoint /bin/sh "+platformImageID+" -c true") {
		t.Fatalf("platform missing from pull/smoke: %v", docker.calls)
	}
}

func TestPrepareImagesWithPolicy_returns_typed_error_when_native_variant_unavailable(t *testing.T) {
	// Given
	docker := &platformDockerFake{
		daemonRaw: "linux/aarch64",
		present:   true,
		identity:  imageIdentity{ID: platformImageID, OS: "linux", Architecture: "amd64", RepoDigests: []string{platformIndexRef}},
		pullErr:   errors.New("no matching manifest for linux/arm64"),
	}

	// When
	_, err := prepareImagesWithPolicy(context.Background(), ImagePrepareConfig{TargetPlatform: platform.TargetAuto}, []runbundle.Case{{CaseID: "amd64-only", Image: platformIndexRef}}, nil, docker)

	// Then
	var nativeErr *platform.NativeUnavailableError
	if !errors.As(err, &nativeErr) || !errors.Is(err, platform.ErrNativeUnavailable) || nativeErr.Required != platform.PlatformLinuxARM64 {
		t.Fatalf("expected actionable native-unavailable error, got %T %v", err, err)
	}
	if containsDockerCommand(docker.calls, "run") {
		t.Fatalf("wrong-platform image reached smoke: %v", docker.calls)
	}
}

func TestPrepareImagesWithPolicy_does_not_misreport_transport_failure_as_native_unavailable(t *testing.T) {
	// Given
	docker := &platformDockerFake{
		daemonRaw: "linux/aarch64",
		identity:  imageIdentity{ID: platformImageID, OS: "linux", Architecture: "arm64"},
		pullErr:   errors.New("dial tcp: registry connection refused"),
	}

	// When
	_, err := prepareImagesWithPolicy(context.Background(), ImagePrepareConfig{TargetPlatform: platform.TargetAuto}, []runbundle.Case{{CaseID: "offline", Image: platformIndexRef}}, nil, docker)

	// Then
	if err == nil || errors.Is(err, platform.ErrNativeUnavailable) || !strings.Contains(err.Error(), "registry connection refused") {
		t.Fatalf("transport failure was misclassified: %T %v", err, err)
	}
}

func TestImageIdentityDigestReference_prefers_original_repository_for_digest_input(t *testing.T) {
	// Given
	identity := imageIdentity{
		ID: platformImageID,
		RepoDigests: []string{
			"mirror.test/other@sha256:" + strings.Repeat("d", 64),
			platformChildRef,
		},
	}

	// When
	got := identity.DigestReference(platformIndexRef)

	// Then
	if got != platformChildRef {
		t.Fatalf("resolved digest = %q, want original repository digest %q", got, platformChildRef)
	}
}

func containsDockerCall(calls [][]string, expected string) bool {
	for _, call := range calls {
		if strings.Join(call, " ") == expected {
			return true
		}
	}
	return false
}

func containsDockerCommand(calls [][]string, command string) bool {
	for _, call := range calls {
		if len(call) > 0 && call[0] == command {
			return true
		}
	}
	return false
}
