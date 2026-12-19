package setup

import (
	"context"
	"testing"

	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func TestPrepareAndBuildCarryTargetBudgetProfileAndVersion(t *testing.T) {
	session, draft := testSession(t)
	draft.TargetPlatform = platform.Target(platform.PlatformLinuxARM64)
	draft.ExecutionProfile = "ordinary"
	draft.CodexVersion = "0.154.0"
	draft.AgentDeadlineSeconds = 45
	draft.ObservedInputTokens = 1_000
	draft.ObservedOutputTokens = 200
	draft.ObservedTotalTokens = 1_100
	var preparedTarget platform.Target
	session.config.PrepareImages = func(_ context.Context, cfg localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) ([]runbundle.Case, error) {
		preparedTarget = cfg.TargetPlatform
		return cases, nil
	}

	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
	if err != nil {
		t.Fatal(err)
	}

	if preparedTarget != draft.TargetPlatform || run.Executor.TargetPlatform != draft.TargetPlatform {
		t.Fatalf("target prep=%q executor=%q want=%q", preparedTarget, run.Executor.TargetPlatform, draft.TargetPlatform)
	}
	execution := run.Bundle.ResolvedSnapshot.Execution
	if execution.TargetPlatform != draft.TargetPlatform {
		t.Fatalf("bundle target = %q", execution.TargetPlatform)
	}
	wantBudget := runbundle.AgentBudget{DeadlineSeconds: 45, ObservedInputTokens: 1_000, ObservedOutputTokens: 200, ObservedTotalTokens: 1_100}
	if execution.AgentBudget == nil || *execution.AgentBudget != wantBudget {
		t.Fatalf("bundle budget = %#v", execution.AgentBudget)
	}
	input := run.Bundle.ResolvedSnapshot.Agent.Config.Input
	if input["execution_profile"] != "ordinary" || input["codex_version"] != "0.154.0" {
		t.Fatalf("Codex controls = %#v", input)
	}
}

func TestBuildLeavesAgentBudgetNilWhenEveryControlIsDisabled(t *testing.T) {
	session, draft := testSession(t)
	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
	if err != nil {
		t.Fatal(err)
	}
	if run.Bundle.ResolvedSnapshot.Execution.AgentBudget != nil {
		t.Fatalf("disabled budget = %#v, want nil", run.Bundle.ResolvedSnapshot.Execution.AgentBudget)
	}
}

func TestPrepareReportsResolvedDockerPlatformPolicy(t *testing.T) {
	session, draft := testSession(t)
	draft.TargetPlatform = platform.Target(platform.PlatformLinuxAMD64)
	want := platform.Policy{
		Requested:    draft.TargetPlatform,
		DaemonNative: platform.PlatformLinuxARM64,
		Effective:    platform.PlatformLinuxAMD64,
		Mode:         platform.ModeEmulation,
	}
	session.config.PrepareImages = nil
	session.config.PrepareImagesWithPolicy = func(_ context.Context, cfg localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) (localexecutor.ImagePreparationResult, error) {
		if cfg.TargetPlatform != draft.TargetPlatform {
			t.Fatalf("prepare target = %q, want %q", cfg.TargetPlatform, draft.TargetPlatform)
		}
		return localexecutor.ImagePreparationResult{Cases: cases, Platform: want}, nil
	}

	prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Platform == nil || *prepared.Platform != want {
		t.Fatalf("prepared platform = %#v, want %#v", prepared.Platform, want)
	}
}

func TestPrepareValidatesPreparedImageAgainstRequestedTarget(t *testing.T) {
	for _, requested := range []platform.Target{platform.Target(platform.PlatformLinuxARM64), platform.TargetAuto} {
		t.Run(string(requested), func(t *testing.T) {
			session, draft := testSession(t)
			draft.TargetPlatform = requested
			session.config.PrepareImages = nil
			session.config.PrepareImagesWithPolicy = func(_ context.Context, cfg localexecutor.ImagePrepareConfig, cases []runbundle.Case, _ func(localexecutor.ImageProgress)) (localexecutor.ImagePreparationResult, error) {
				prepared := append([]runbundle.Case(nil), cases...)
				for index := range prepared {
					prepared[index].PreparedImageID = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
					prepared[index].ResolvedImageDigest = "alpine@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
					prepared[index].TargetPlatform = cfg.TargetPlatform
					prepared[index].ImagePlatform = platform.PlatformLinuxARM64
				}
				return localexecutor.ImagePreparationResult{
					Cases: prepared,
					Platform: platform.Policy{
						Requested:    cfg.TargetPlatform,
						DaemonNative: platform.PlatformLinuxARM64,
						Effective:    platform.PlatformLinuxARM64,
						Mode:         platform.ModeNative,
					},
				}, nil
			}

			prepared, err := session.Prepare(context.Background(), draft.Basics, nil)
			if err != nil {
				t.Fatal(err)
			}
			run, err := session.Build(context.Background(), wizard.Result{Draft: draft, Prepared: prepared})
			if err != nil {
				t.Fatal(err)
			}
			if got := run.Bundle.ResolvedSnapshot.Execution.TargetPlatform; got != requested {
				t.Fatalf("execution target = %q, want %q", got, requested)
			}
			for index, testCase := range run.Bundle.ResolvedSnapshot.Cases {
				if testCase.TargetPlatform != requested || testCase.ImagePlatform != platform.PlatformLinuxARM64 {
					t.Fatalf("case[%d] requested=%q effective=%q", index, testCase.TargetPlatform, testCase.ImagePlatform)
				}
			}
		})
	}
}
