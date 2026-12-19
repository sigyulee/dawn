package app

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/missioncontrol"
	"dawn.local/dawn/cli/internal/remotesuite"
	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/store"
	"dawn.local/dawn/runner/runner-local/localexecutor"
	"dawn.local/dawn/runner/runner-local/localrunner"
)

type capturedRun struct {
	executor localexecutor.Config
	service  localrunner.Config
	monitor  missioncontrol.Config
	source   capturingRunnerService
	services int
}

func captureRunEngine(t *testing.T) *capturedRun {
	t.Helper()
	oldExecutor, oldService, oldMonitor := newLocalExecutor, newLocalRunnerService, launchMissionControl
	t.Cleanup(func() {
		newLocalExecutor, newLocalRunnerService, launchMissionControl = oldExecutor, oldService, oldMonitor
	})
	captured := &capturedRun{}
	newLocalExecutor = func(cfg localexecutor.Config) (engine.Executor, error) {
		captured.executor = cfg
		return fakeExecutor{}, nil
	}
	newLocalRunnerService = func(cfg localrunner.Config) (runnerapi.Service, error) {
		captured.service = cfg
		captured.services++
		return &captured.source, nil
	}
	launchMissionControl = func(_ context.Context, cfg missioncontrol.Config) (missioncontrol.Outcome, error) {
		captured.monitor = cfg
		return missioncontrol.Outcome{FinalRun: store.Run{RunID: cfg.RunID, State: domain.RunStateCompleted}}, nil
	}
	return captured
}

func TestRunStorageAuthAndDockerSettingsStayOutsideBundle(t *testing.T) {
	captured := captureRunEngine(t)
	oldCompile := compileBundle
	t.Cleanup(func() { compileBundle = oldCompile })
	compileBundle = func(in compiler.CompileInput) (runbundle.Bundle, error) {
		if len(in.RunEnv) > 0 {
			t.Fatal("container credentials reached compiler")
		}
		return runbundle.Bundle{ResolvedSnapshot: runbundle.ResolvedSnapshot{Execution: runbundle.Execution{MaxConcurrency: 3}}}, nil
	}
	root := t.TempDir()
	var out, errOut bytes.Buffer
	err := New(&out, &errOut).Run(context.Background(), []string{"run", "--suite", "fixture", "--agent-config", "fixture", "--eval", "fixture", "--agent-server-binary", "fixture-agent-server", "--auth-mode", "codex_access_token", "--agent-env", "CODEX_ACCESS_TOKEN=fixture-private-token", "--docker-context", "selected-daemon", "--scratch-dir", filepath.Join(root, "scratch"), "--volume-root", filepath.Join(root, "volumes"), "--image-archive-dir", filepath.Join(root, "images"), "--output", filepath.Join(root, "run")})
	if err != nil {
		t.Fatal(err)
	}
	if captured.executor.AuthMode != "codex_access_token" || captured.executor.Env["CODEX_ACCESS_TOKEN"] != "fixture-private-token" || captured.executor.DockerContext != "selected-daemon" {
		t.Fatal("executor settings lost")
	}
	if captured.executor.ScratchRoot != filepath.Join(root, "scratch") || captured.executor.VolumeRoot != filepath.Join(root, "volumes") || captured.executor.ImageArchiveDir != filepath.Join(root, "images") {
		t.Fatal("storage settings lost")
	}
	if captured.monitor.RunDir != filepath.Join(root, "run") || captured.monitor.DockerContext != "selected-daemon" || captured.monitor.DockerBinary != "docker" {
		t.Fatal("monitor targets wrong run/daemon")
	}
	payload, err := json.Marshal(captured.source.submitInput.Bundle)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload)+out.String()+errOut.String(), "fixture-private-token") {
		t.Fatal("credential persisted in public output")
	}
}

func TestRepeatedSuitesUseOneGlobalWorkerPool(t *testing.T) {
	captured := captureRunEngine(t)
	oldCompile := compileBundle
	t.Cleanup(func() { compileBundle = oldCompile })
	compileBundle = func(in compiler.CompileInput) (runbundle.Bundle, error) {
		if in.PreparedSuites == nil || len(in.PreparedSuites.Cases) != 2 {
			t.Fatal("multiple suites were not prepared")
		}
		return runbundle.Bundle{Source: runbundle.Source{Suites: in.PreparedSuites.Sources}, ResolvedSnapshot: runbundle.ResolvedSnapshot{Cases: in.PreparedSuites.Cases, Execution: runbundle.Execution{MaxConcurrency: 3}}}, nil
	}
	root := t.TempDir()
	for _, name := range []string{"a", "b"} {
		suite := filepath.Join(root, name)
		writeTestFile(t, filepath.Join(suite, "suite.toml"), "kind = \"test_suite\"\nname = \""+name+"\"\ncases = [\"same-case\"]\n")
		caseDir := filepath.Join(suite, "cases", "same-case")
		writeTestFile(t, filepath.Join(caseDir, "case.toml"), "kind = \"test_case\"\nname = \"same-case\"\nimage = \"fixture:latest\"\n")
		writeTestFile(t, filepath.Join(caseDir, "prompt.md"), "fixture")
		writeTestFile(t, filepath.Join(caseDir, "tests", "test.sh"), "#!/bin/sh\nexit 0\n")
	}
	var out bytes.Buffer
	err := New(&out, &out).Run(context.Background(), []string{"run", "--suite", filepath.Join(root, "a"), "--suite", filepath.Join(root, "b"), "--agent-config", "fixture", "--eval", "fixture", "--agent-server-binary", "fixture-agent-server"})
	if err != nil {
		t.Fatal(err)
	}
	cases := captured.source.submitInput.Bundle.ResolvedSnapshot.Cases
	if captured.services != 1 || captured.service.EngineConfig.WorkerCount != 3 || len(cases) != 2 || cases[0].CaseID == cases[1].CaseID {
		t.Fatal("suite execution was not globally pooled and namespaced")
	}
}

func TestRunRejectsPruningDifferentDockerContext(t *testing.T) {
	var out bytes.Buffer
	err := New(&out, &out).Run(context.Background(), []string{"run", "--suite", "fixture", "--agent-config", "fixture", "--eval", "fixture", "--docker-context", "remote", "--prune-built-image", "1"})
	if err == nil || !strings.Contains(err.Error(), "--prune-built-image cannot be combined") {
		t.Fatalf("unsafe pruning selection accepted: %v", err)
	}
}

func TestRunSelectedCacheReachesRemoteResolverAndEmbeddedProvider(t *testing.T) {
	captured := captureRunEngine(t)
	oldCompile, oldRemote, oldProvider := compileBundle, resolveRemoteSuite, newCachedAgentServerProvider
	t.Cleanup(func() {
		compileBundle, resolveRemoteSuite, newCachedAgentServerProvider = oldCompile, oldRemote, oldProvider
	})
	root := t.TempDir()
	provider := &stubAgentServerBinaryProvider{}
	var remoteCache, providerCache string
	resolveRemoteSuite = func(_ context.Context, in remotesuite.ResolveInput) (remotesuite.Result, error) {
		remoteCache = in.CacheRoot
		return remotesuite.Result{LocalPath: "/fixture/remote", SuiteGit: &runbundle.SuiteGitRef{RepoURL: "https://github.com/example/suites", ResolvedCommit: "0123456789abcdef0123456789abcdef01234567", Subdir: "suite"}}, nil
	}
	newCachedAgentServerProvider = func(path string) (localexecutor.AgentServerBinaryProvider, error) {
		providerCache = path
		return provider, nil
	}
	compileBundle = func(in compiler.CompileInput) (runbundle.Bundle, error) { return validRemoteSuiteRunBundle(t), nil }
	var out bytes.Buffer
	err := New(&out, &out).Run(context.Background(), []string{"run", "--suite", "git::https://github.com/example/suites.git//suite", "--agent-config", "fixture", "--eval", "fixture", "--cache-dir", root})
	if err != nil {
		t.Fatal(err)
	}
	if remoteCache != root || providerCache != root || captured.executor.AgentServerBinaryProvider != provider {
		t.Fatal("cache selection did not reach resolver and provider")
	}
}

func TestMalformedAgentEnvDoesNotEchoCredential(t *testing.T) {
	var out bytes.Buffer
	err := New(&out, &out).Run(context.Background(), []string{"run", "--agent-env", "private-malformed-token"})
	if err == nil {
		t.Fatal("malformed env accepted")
	}
	if strings.Contains(err.Error()+out.String(), "private-malformed-token") {
		t.Fatal("flag parser echoed the credential")
	}
}
