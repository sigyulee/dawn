//go:build integration

package localexecutor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestPrepareImagesRealDocker_rejects_single_arch_amd64_image_in_native_arm64_mode(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	docker, err := newLocalDockerImageResolver("docker")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := resolveDockerPlatformPolicy(ctx, platform.TargetAuto, docker)
	if err != nil {
		t.Skipf("Docker daemon is unavailable: %v", err)
	}
	if policy.Effective != platform.PlatformLinuxARM64 {
		t.Skipf("native wrong-architecture proof requires ARM64 daemon, got %s", policy.Effective)
	}

	contextDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(contextDir, "Dockerfile"), []byte("FROM scratch\nLABEL dawn.architecture=amd64-only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tag := fmt.Sprintf("dawn-test-amd64-only:%d", time.Now().UnixNano())
	if _, err := docker.runDocker(ctx, "build", "--platform", "linux/amd64", "-t", tag, contextDir); err != nil {
		t.Fatalf("build single-arch amd64 fixture: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if _, err := docker.runDocker(cleanupCtx, "image", "rm", tag); err != nil && !isDockerImageNotFound(err) {
			t.Errorf("remove single-arch fixture: %v", err)
		}
	})
	identity, err := inspectImageIdentity(ctx, docker, tag)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := identity.Platform()
	if err != nil {
		t.Fatal(err)
	}
	if actual != platform.PlatformLinuxAMD64 {
		t.Fatalf("fixture platform = %s, want linux/amd64", actual)
	}

	_, err = PrepareImagesWithPolicy(ctx, ImagePrepareConfig{TargetPlatform: platform.TargetAuto}, []runbundle.Case{{CaseID: "amd64-only", Image: identity.ID}}, nil)
	var unavailable *platform.NativeUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Required != platform.PlatformLinuxARM64 || unavailable.Actual != platform.PlatformLinuxAMD64 {
		t.Fatalf("wrong-architecture image was not rejected with native-unavailable metadata: %T %v", err, err)
	}
	t.Logf("requested=%s native=%s rejected_id=%s actual=%s error=%q", policy.Requested, policy.Effective, identity.ID, actual, err)
}
