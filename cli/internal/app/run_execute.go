package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"dawn.local/dawn/cli/internal/datasource"
	"dawn.local/dawn/cli/internal/missioncontrol"
	"dawn.local/dawn/cli/internal/plaincontrol"
	"dawn.local/dawn/cli/internal/setup"
	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-local/localexecutor"
	"dawn.local/dawn/runner/runner-local/localrunner"
)

type localRunRequest struct {
	Submit                   runnerapi.SubmitInput
	Executor                 localexecutor.Config
	PruneEvery               int
	NonInteractive           bool
	ExitOnComplete           bool
	Timeout                  time.Duration
	CustomBindInventoryKnown bool
	PreparationTimings       *setup.PreparationTimings
}

// executeLocalRun is the common engine boundary for CLI and guided setup.
func (a *App) executeLocalRun(ctx context.Context, request localRunRequest) (returnErr error) {
	if err := validateExecutionPreflight(request); err != nil {
		return err
	}
	workerCount, err := localWorkerCount(request.Submit.Bundle.ResolvedSnapshot.Execution.MaxConcurrency)
	if err != nil {
		return err
	}
	if instances := len(request.Submit.Bundle.ResolvedSnapshot.Instances); instances > 0 && workerCount > instances {
		workerCount = instances
	}
	if request.Submit.Bundle.ResolvedSnapshot.Execution.Mode == runbundle.ExecutionModeOracleRun {
		request.Executor.AuthMode = ""
		cleanEnv := make(map[string]string, len(request.Executor.Env))
		for key, value := range request.Executor.Env {
			if key != "OPENAI_API_KEY" && key != "CODEX_API_KEY" && key != "CODEX_ACCESS_TOKEN" && key != "DAWN_AUTH_MODE" {
				cleanEnv[key] = value
			}
		}
		request.Executor.Env = cleanEnv
	}
	executor, err := newLocalExecutor(request.Executor)
	if err != nil {
		return fmt.Errorf("create agent executor: %w", err)
	}
	svc, err := newLocalRunnerService(localrunner.Config{
		Executor:              executor,
		DockerBinary:          request.Executor.DockerBinary,
		GlobalImagePruneEvery: request.PruneEvery,
		EngineConfig:          engine.Config{WorkerCount: workerCount},
	})
	if err != nil {
		return fmt.Errorf("create local runner service: %w", err)
	}

	dataSource, err := datasource.NewRunnerServiceSource(svc)
	if err != nil {
		return fmt.Errorf("create run datasource: %w", err)
	}

	resolvedRunName := strings.TrimSpace(request.Submit.Name)
	if resolvedRunName == "" {
		resolvedRunName = strings.TrimSpace(request.Submit.Bundle.ResolvedSnapshot.Name)
	}
	if resolvedRunName == "" {
		resolvedRunName = "local-run"
	}

	request.Submit.Name = resolvedRunName
	run, err := dataSource.SubmitRun(ctx, request.Submit)
	if err != nil {
		return fmt.Errorf("submit run: %w", err)
	}
	if request.CustomBindInventoryKnown {
		if err := writeRunMetadataWhenMaterialized(request.Submit.OutputDir, metadataForRequest(request)); err != nil {
			return err
		}
	}

	runnerCtx, runnerCancel := context.WithCancel(ctx)
	defer runnerCancel()
	svc.Start(runnerCtx)
	var outcome missioncontrol.Outcome
	shutdownDone := false
	stop := func() error {
		if shutdownDone {
			return nil
		}
		shutdownDone = true
		if _, ok := svc.(localrunner.Lifecycle); !ok {
			runnerCancel()
			return nil
		}
		interrupted := ctx.Err() != nil || outcome.Aborted || returnErr != nil
		if interrupted {
			fmt.Fprintln(a.stderr, "Stopping agents and saving progress...")
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		cleanupErr := shutdownLocalRunner(cleanupCtx, svc, run.RunID)
		runnerCancel()
		if interrupted {
			fmt.Fprintf(a.stderr, "Saved run: %s\n", request.Submit.OutputDir)
		}
		return cleanupErr
	}
	defer func() { returnErr = errors.Join(returnErr, stop()) }()

	missionControlCtx := ctx
	missionControlCancel := func() {}
	if request.Timeout > 0 {
		missionControlCtx, missionControlCancel = context.WithTimeout(ctx, request.Timeout)
	}
	defer missionControlCancel()
	if request.NonInteractive {
		outcome, err = launchPlainControl(missionControlCtx, plaincontrol.Config{
			RunID:  run.RunID,
			RunDir: request.Submit.OutputDir,
			Source: dataSource,
			Out:    a.stdout,
		})
		if err != nil {
			return fmt.Errorf("run non-interactive monitor: %w", err)
		}
	} else {
		localSource, err := missioncontrol.NewLocalSource(dataSource, request.Submit.OutputDir)
		if err != nil {
			return fmt.Errorf("create mission-control local source: %w", err)
		}
		configureTUIRenderer(a.stdout)
		outcome, err = launchMissionControl(missionControlCtx, missioncontrol.Config{
			RunID:            run.RunID,
			RunDir:           request.Submit.OutputDir,
			DockerBinary:     request.Executor.DockerBinary,
			DockerContext:    request.Executor.DockerContext,
			Source:           localSource,
			TextPreviewLimit: missioncontrol.DefaultTextPreviewLimit,
			ExitOnComplete:   request.ExitOnComplete,
		})
		if err != nil {
			return fmt.Errorf("run mission control: %w", err)
		}
	}
	if err := stop(); err != nil {
		return fmt.Errorf("finish local runner: %w", err)
	}
	finalRun := outcome.FinalRun
	if strings.TrimSpace(finalRun.RunID) == "" {
		finalRun = run
	}
	if outcome.Aborted {
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if snapshot, err := svc.GetRunSnapshot(readCtx, run.RunID, runnerapi.SnapshotOptions{}); err == nil && snapshot.Run.RunID != "" {
			finalRun = snapshot.Run
		}
	}

	fmt.Fprintf(a.stdout, "run_id: %s\n", finalRun.RunID)
	fmt.Fprintf(a.stdout, "state: %s\n", finalRun.State)
	fmt.Fprintf(a.stdout, "run_dir: %s\n", request.Submit.OutputDir)

	if outcome.Aborted {
		return fmt.Errorf("run %s aborted before terminal state", finalRun.RunID)
	}
	if string(finalRun.State) != "completed" {
		return fmt.Errorf("run %s finished in state %s", finalRun.RunID, finalRun.State)
	}
	return nil
}
