package updater

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallScriptInstallsLatestStableRelease(t *testing.T) {
	checkInstallScript(t, testArchive(t, "script-installed"), true)
}

func TestIncompleteArchiveLeavesExistingInstallationAlone(t *testing.T) {
	checkInstallScript(t, testArchiveWithEntries(t, map[string]string{
		"dawn": "replacement",
		"configs/agent-definitions/codex/definition.toml":         "new-config",
		"configs/example-agent-configs/codex-unified/config.toml": "new-config",
	}), false)
}

func checkInstallScript(t *testing.T, archive []byte, valid bool) {
	t.Helper()
	assetName := "dawn_v0.4.0_linux_amd64.tar.gz"
	checksumName := "dawn_v0.4.0_SHA256SUMS.txt"

	checksum := mustChecksum(t, archive)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/"+testReleaseRepo+"/releases/latest":
			writeJSON(t, w, releaseInfo{TagName: "v0.4.0"})
		case r.URL.Path == "/"+testReleaseRepo+"/releases/download/v0.4.0/"+assetName:
			_, _ = w.Write(archive)
		case r.URL.Path == "/"+testReleaseRepo+"/releases/download/v0.4.0/"+checksumName:
			_, _ = w.Write([]byte(checksum + "  ./" + assetName + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	tmpDir := t.TempDir()
	installDir := filepath.Join(tmpDir, "bin")
	metadataPath := filepath.Join(tmpDir, "install.json")
	binaryPath := filepath.Join(installDir, "dawn")
	home := filepath.Join(tmpDir, ".dawn")
	configPath := filepath.Join(home, "configs", "agent-definitions", "codex", "definition.toml")
	userFile := filepath.Join(home, "suites", "local", "user.txt")
	for path, data := range map[string]string{binaryPath: "previous", configPath: "previous-config", userFile: "unchanged"} {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", installScriptPath(t))
	cmd.Env = append(os.Environ(),
		"HOME="+tmpDir, "DAWN_HOME="+home,
		"PATH="+os.Getenv("PATH"),
		"DAWN_API_BASE_URL="+server.URL,
		"DAWN_DOWNLOAD_BASE_URL="+server.URL,
		"DAWN_RELEASE_REPO="+testReleaseRepo,
		"DAWN_INSTALL_DIR="+installDir,
		"DAWN_METADATA_PATH="+metadataPath,
		"DAWN_TARGET_OS=linux",
		"DAWN_TARGET_ARCH=amd64",
	)
	output, err := cmd.CombinedOutput()
	if readFile(t, userFile) != "unchanged" {
		t.Fatal("user files changed")
	}
	if !valid {
		if err == nil || !strings.Contains(string(output), "missing required directory") {
			t.Fatalf("expected incomplete release error, got %v: %s", err, output)
		}
		if readFile(t, binaryPath) != "previous" || readFile(t, configPath) != "previous-config" {
			t.Fatal("installation changed before validation")
		}
		if _, err := os.Stat(metadataPath); !os.IsNotExist(err) {
			t.Fatalf("metadata created: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("install script failed: %v\n%s", err, output)
	}

	if got := strings.TrimSpace(readFile(t, binaryPath)); got != "script-installed" {
		t.Fatalf("binary contents = %q", got)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(tmpDir, ".dawn", "configs", "example-agent-configs", "codex-unified", "config.toml"))); got != "starter-agent-config" {
		t.Fatalf("starter agent config contents = %q", got)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(tmpDir, ".dawn", "configs", "example-eval-configs", "default.toml"))); got != "starter-eval-config" {
		t.Fatalf("starter eval config contents = %q", got)
	}
	body := readFile(t, metadataPath)
	for _, want := range []string{
		`"installed_via": "official-installer"`,
		`"channel": "stable"`,
		`"installed_version": "v0.4.0"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metadata missing %q: %s", want, body)
		}
	}
	for _, want := range []string{
		"Installed starter configs to " + filepath.Join(tmpDir, ".dawn", "configs"),
	} {
		if !strings.Contains(string(output), want) {
			t.Fatalf("install output missing %q:\n%s", want, output)
		}
	}
}

func installScriptPath(t *testing.T) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("resolve caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(currentFile), "..", "..", "..", "scripts", "install.sh"))
}
