//go:build integration

package integration

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const elfMachineAArch64 = "183"

func TestFakeAgentImageEmbedsNativeARM64Server(t *testing.T) {
	ensureIntegrationEnv(t)
	if got := selectedDockerDaemonPlatform(t); got != "linux/arm64" {
		t.Skipf("native ARM64 image proof requires an ARM64 Docker daemon, got %s", got)
	}
	ensureFakeImageBuilt(t)

	imagePlatform := runDockerOutput(t, "image", "inspect", fakeImageTag, "--format", "{{.Os}}/{{.Architecture}}")
	if imagePlatform != "linux/arm64" {
		t.Fatalf("image platform = %q, want linux/arm64", imagePlatform)
	}
	elfMachine := runDockerOutput(t,
		"run", "--rm", "--platform", "linux/arm64", "--pull", "never",
		"--entrypoint", "/bin/sh", fakeImageTag,
		"-c", "od -An -t u2 -j 18 -N 2 /usr/local/bin/fake-agent-server | tr -d ' '",
	)
	if elfMachine != elfMachineAArch64 {
		t.Fatalf("embedded server ELF machine = %q, want %s (AArch64)", elfMachine, elfMachineAArch64)
	}

	containerID := runDockerOutput(t,
		"run", "-d", "--platform", "linux/arm64", "--pull", "never",
		"--label", "dawn.native_smoke=true", fakeImageTag,
	)
	t.Cleanup(func() {
		output, err := exec.Command("docker", "rm", "-f", containerID).CombinedOutput()
		if err != nil && !strings.Contains(strings.ToLower(string(output)), "no such container") {
			t.Errorf("remove native smoke container: %v: %s", err, output)
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for {
		ready, err := exec.Command("docker", "exec", containerID, "wget", "-qO-", "http://127.0.0.1:8080/readyz").CombinedOutput()
		if err == nil && strings.Contains(string(ready), `"status":"ready"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("native embedded agent-server did not become ready: %v: %s", err, ready)
		}
		time.Sleep(100 * time.Millisecond)
	}
	graderOutput := runDockerOutput(t, "exec", containerID, "/dawn/tests/run-eval")
	if !strings.Contains(graderOutput, "fake eval test: success") {
		t.Fatalf("native grader output = %q", graderOutput)
	}
	t.Logf("native image=%s platform=%s elf_machine=%s embedded_server=ready grader=%q", fakeImageTag, imagePlatform, elfMachine, graderOutput)
}

func selectedDockerDaemonPlatform(t *testing.T) string {
	t.Helper()
	raw := runDockerOutput(t, "info", "--format", "{{.OSType}}/{{.Architecture}}")
	normalized, err := normalizeDaemonPlatform(raw)
	if err != nil {
		t.Fatal(err)
	}
	return normalized
}

func runDockerOutput(t *testing.T, args ...string) string {
	t.Helper()
	output, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", strings.Join(args, " "), err, output)
	}
	trimmed := strings.TrimSpace(string(output))
	if trimmed == "" {
		t.Fatalf("docker %s returned empty output", strings.Join(args, " "))
	}
	return trimmed
}

func normalizeDaemonPlatform(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "linux/aarch64", "linux/arm64", "linux/arm64/v8":
		return "linux/arm64", nil
	case "linux/x86_64", "linux/x86-64", "linux/amd64":
		return "linux/amd64", nil
	default:
		return "", fmt.Errorf("unsupported Docker daemon platform %q", raw)
	}
}
