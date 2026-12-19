package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func TestSelectionRealMaterializePrepareBuildEmitsArtifact(t *testing.T) {
	// Given
	artifactRoot := t.TempDir()
	if err := os.MkdirAll(artifactRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	fixtureRoot := t.TempDir()
	repositoryRoot := filepath.Join(fixtureRoot, "repository \t\n")
	suitePath := createSuite(t, repositoryRoot, "first")
	writeFixture(t, filepath.Join(suitePath, "preamble-prompt.md"), "selection preamble\n", 0o600)
	runSelectionGit(t, repositoryRoot, "init", "--quiet")
	runSelectionGit(t, repositoryRoot, "remote", "add", "origin", "https://github.com/example/selection.git")
	runSelectionGit(t, repositoryRoot, "add", ".")
	runSelectionGit(t, repositoryRoot, "-c", "user.name=Dawn Test", "-c", "user.email=dawn@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "commit", "--quiet", "-m", "fixture")
	commit := strings.TrimSpace(runSelectionGit(t, repositoryRoot, "rev-parse", "HEAD"))
	packPath := filepath.Join(fixtureRoot, "selection.json \t\n")
	manifest := fmt.Sprintf(`{"schema_version":1,"name":"selection","source":{"repository":"example/selection","commit":%q},"sets":{"small":{"purpose":"selection","n_tasks":1}},"tasks":[{"id":"case-one","suite":"first","sets":["small"],"case_path":"first/cases/case-one","prompt_path":"first/cases/case-one/prompt.md","test_entrypoint":"first/cases/case-one/tests/test.sh","evidence_files":[]}]}`, commit)
	writeFixture(t, packPath, manifest, 0o600)
	session, draft := testSession(t)
	draft.Suites = []string{"selection::" + packPath + "#small"}
	draft.CacheRoot = filepath.Join(fixtureRoot, "cache \t\n")
	draft.ScratchRoot = filepath.Join(fixtureRoot, "scratch \t\n")
	draft.ImageArchiveDir = filepath.Join(fixtureRoot, "archive \t\n")
	draft.OutputRoot = filepath.Join(fixtureRoot, "output \t\n")
	draft.VolumeRoot = filepath.Join(fixtureRoot, "volume \t\n")
	var sourceSelection selections.MaterializedSelection
	session.config.MaterializeSelection = func(ctx context.Context, input selections.MaterializeInput) (selections.MaterializedSelection, error) {
		input.RepositoryRoot = repositoryRoot
		materialized, err := selections.Materialize(ctx, input)
		sourceSelection = materialized
		return materialized, err
	}
	session.config.PrepareImages = func(_ context.Context, _ localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		for index := range cases {
			cases[index].TargetPlatform = platform.TargetAuto
			cases[index].PreparedImageID = "sha256:" + strings.Repeat("b", 64)
			cases[index].ResolvedImageDigest = "alpine@sha256:" + strings.Repeat("c", 64)
			cases[index].ImagePlatform = platform.PlatformLinuxARM64
		}
		return cases, nil
	}

	// When
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if err := runbundle.Validate(run.Bundle); err != nil {
		t.Fatal(err)
	}
	caseProvenance := run.Bundle.ResolvedSnapshot.Cases[0].Provenance
	selectedCase := run.Bundle.Source.Selections[0].Cases[0]
	if caseProvenance.Protocol.ImagePlatform != platform.PlatformLinuxARM64 || selectedCase.ProtocolFingerprintSHA256 != caseProvenance.ProtocolFingerprintSHA256 {
		t.Fatal("actual image protocol is not bound to the run selection lock")
	}
	if sourceSelection.Lock.Cases[0].ProtocolFingerprintSHA256 != "" {
		t.Fatal("immutable cached source lock was rebound in place")
	}
	if prepared.SuitePaths[0] != sourceSelection.Suites[0].Path || run.OutputRoot != draft.OutputRoot || run.Executor.VolumeRoot != draft.VolumeRoot {
		t.Fatal("literal chosen targets changed before Build")
	}
	writeSelectionJSON(t, filepath.Join(artifactRoot, "source-lock.json"), sourceSelection.Lock)
	writeSelectionJSON(t, filepath.Join(artifactRoot, "bundle.json"), run.Bundle)
	pathContext, err := selections.ResolveSourcePath(draft.Suites[0])
	if err != nil {
		t.Fatal(err)
	}
	readback := struct {
		PackPath            selections.SourcePathContext `json:"pack_path"`
		MaterializedRoot    string                       `json:"materialized_root"`
		PreparedSuitePath   string                       `json:"prepared_suite_path"`
		OutputRoot          string                       `json:"output_root"`
		VolumeRoot          string                       `json:"volume_root"`
		ImagePlatform       platform.Platform            `json:"image_platform"`
		ResolvedImage       string                       `json:"resolved_image"`
		TaskFingerprint     string                       `json:"task_fingerprint"`
		ProtocolFingerprint string                       `json:"protocol_fingerprint"`
	}{
		PackPath: pathContext, MaterializedRoot: sourceSelection.Root, PreparedSuitePath: prepared.SuitePaths[0],
		OutputRoot: run.OutputRoot, VolumeRoot: run.Executor.VolumeRoot, ImagePlatform: caseProvenance.Protocol.ImagePlatform,
		ResolvedImage: caseProvenance.Protocol.ResolvedImageDigest, TaskFingerprint: caseProvenance.TaskContentFingerprintSHA256,
		ProtocolFingerprint: caseProvenance.ProtocolFingerprintSHA256,
	}
	writeSelectionJSON(t, filepath.Join(artifactRoot, "readback.json"), readback)
	t.Logf("selection materialize→prepare→Build artifact: %s", artifactRoot)
}

func runSelectionGit(t *testing.T, directory string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", args...)
	command.Dir = directory
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return string(output)
}

func writeSelectionJSON(t *testing.T, path string, value any) {
	t.Helper()
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}
