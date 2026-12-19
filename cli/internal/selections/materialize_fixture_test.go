package selections

import (
	"context"
	"crypto/sha1" // #nosec G505 -- Git blob identity is SHA-1 by protocol.
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type pinnedSelectionFixture struct {
	repositoryRoot string
	packPath       string
	cacheRoot      string
	commit         string
	markerPath     string
}

type pinnedFixtureOptions struct {
	evidenceHash string
	missingCase  bool
	withSymlink  bool
	commit       string
}

func createPinnedSelectionFixture(t *testing.T, options pinnedFixtureOptions) pinnedSelectionFixture {
	t.Helper()
	root := t.TempDir()
	repositoryRoot := filepath.Join(root, "repository")
	markerPath := filepath.Join(root, "script-was-executed")
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-one", "suite.toml"), "kind = \"test_suite\"\nname = \"suite one\"\ndescription = \"preserved metadata\"\ncases = [\"keep\", \"drop\"]\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-one", "preamble-prompt.md"), "exact preamble\n\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-one", "tools", "common.py"), "COMMON = 'exact'\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-one", "tools", "danger.py"), "open("+fmt.Sprintf("%q", markerPath)+", 'w').write('bad')\n", 0o644)
	writeSelectionFixtureCase(t, repositoryRoot, "suite-one", "keep", "committed prompt\n", true)
	writeSelectionFixtureCase(t, repositoryRoot, "suite-one", "drop", "not selected\n", false)
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-two", "suite.toml"), "kind = \"test_suite\"\nname = \"suite two\"\ncases = [\"second\"]\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-two", "README.md"), "suite two common\n", 0o644)
	writeSelectionFixtureCase(t, repositoryRoot, "suite-two", "second", "second prompt\n", false)
	if options.withSymlink {
		linkPath := filepath.Join(repositoryRoot, "suite-one", "tools", "outside")
		if err := os.Symlink("../../outside", linkPath); err != nil {
			t.Fatal(err)
		}
	}
	runSelectionGit(t, repositoryRoot, "init", "--quiet")
	runSelectionGit(t, repositoryRoot, "remote", "add", "origin", "https://github.com/example/synthetic.git")
	runSelectionGit(t, repositoryRoot, "add", ".")
	runSelectionGit(t, repositoryRoot, "-c", "user.name=Dawn Test", "-c", "user.email=dawn@example.invalid", "commit", "--quiet", "-m", "fixture")
	commit := stringSelectionGit(t, repositoryRoot, "rev-parse", "HEAD")
	if options.commit != "" {
		commit = options.commit
	}
	evidenceHash := gitBlobSHA1([]byte("#!/bin/sh\nprintf 'test bytes'\n"))
	if options.evidenceHash != "" {
		evidenceHash = options.evidenceHash
	}
	caseID := "keep"
	if options.missingCase {
		caseID = "missing"
	}
	manifest := fmt.Sprintf(`{
  "schema_version": 1,
  "name": "synthetic pinned selection",
  "source": {"repository": "example/synthetic", "commit": %q},
  "sets": {"small": {"n_tasks": 2, "purpose": "integration fixture"}},
  "tasks": [
    {"id": %q, "suite": "suite-one", "sets": ["small"], "case_path": %q, "prompt_path": %q, "test_entrypoint": %q, "evidence_files": [{"path": %q, "git_blob_sha1": %q}]},
    {"id": "second", "suite": "suite-two", "sets": ["small"], "case_path": "suite-two/cases/second", "prompt_path": "suite-two/cases/second/prompt.md", "test_entrypoint": "suite-two/cases/second/tests/test.sh", "evidence_files": [{"path": "suite-two/cases/second/tests/test.sh", "git_blob_sha1": %q}]}
  ]
}`,
		commit,
		caseID,
		"suite-one/cases/"+caseID,
		"suite-one/cases/"+caseID+"/prompt.md",
		"suite-one/cases/"+caseID+"/tests/test.sh",
		"suite-one/cases/"+caseID+"/tests/test.sh",
		evidenceHash,
		gitBlobSHA1([]byte("#!/bin/sh\nprintf 'test bytes'\n")),
	)
	packPath := filepath.Join(root, "selection.json")
	writeSelectionFixtureFile(t, packPath, manifest, 0o600)
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-one", "cases", "keep", "untracked.py"), "open("+fmt.Sprintf("%q", markerPath)+", 'w').write('bad')\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(repositoryRoot, "suite-one", "cases", "keep", "prompt.md"), "dirty worktree prompt\n", 0o644)
	return pinnedSelectionFixture{repositoryRoot: repositoryRoot, packPath: packPath, cacheRoot: filepath.Join(root, "cache"), commit: commit, markerPath: markerPath}
}

func writeSelectionFixtureCase(t *testing.T, root, suite, caseID, prompt string, oracle bool) {
	t.Helper()
	caseRoot := filepath.Join(root, suite, "cases", caseID)
	writeSelectionFixtureFile(t, filepath.Join(caseRoot, "case.toml"), "kind = \"test_case\"\nname = \""+caseID+"\"\nimage = \"\"\nagent_cwd = \"/workspace\"\ntest_cwd = \"/workspace\"\ntest_timeout_seconds = 30\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(caseRoot, "prompt.md"), prompt, 0o644)
	writeSelectionFixtureFile(t, filepath.Join(caseRoot, "tests", "test.sh"), "#!/bin/sh\nprintf 'test bytes'\n", 0o755)
	writeSelectionFixtureFile(t, filepath.Join(caseRoot, "tests", "data.txt"), "exact test data\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(caseRoot, "env", "Dockerfile"), "FROM scratch\n", 0o644)
	writeSelectionFixtureFile(t, filepath.Join(caseRoot, "env", "environment.txt"), "exact env bytes\n", 0o644)
	if oracle {
		writeSelectionFixtureFile(t, filepath.Join(caseRoot, "oracle", "solve.sh"), "#!/bin/sh\nprintf 'oracle bytes'\n", 0o755)
	}
}

func writeSelectionFixtureFile(t *testing.T, path, value string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), mode); err != nil {
		t.Fatal(err)
	}
}

func runSelectionGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}

func stringSelectionGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0")
	output, err := command.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(output[:len(output)-1])
}

func gitBlobSHA1(body []byte) string {
	hasher := sha1.New() // #nosec G401 -- Git evidence uses the Git object hash algorithm.
	fmt.Fprintf(hasher, "blob %d\x00", len(body))
	hasher.Write(body)
	return hex.EncodeToString(hasher.Sum(nil))
}
