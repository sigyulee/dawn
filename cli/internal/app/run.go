package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"dawn.local/dawn/cli/internal/agentserverembed"
	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/missioncontrol"
	"dawn.local/dawn/cli/internal/plaincontrol"

	"dawn.local/dawn/runner/runner-core/engine"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-local/localexecutor"
	"dawn.local/dawn/runner/runner-local/localrunner"

	"github.com/charmbracelet/x/term"
)

var (
	compileBundle    = compiler.Compile
	newLocalExecutor = func(cfg localexecutor.Config) (engine.Executor, error) {
		return localexecutor.New(cfg)
	}
	newAgentServerBinaryProvider = func() (localexecutor.AgentServerBinaryProvider, error) {
		return agentserverembed.NewProvider()
	}
	newLocalRunnerService = localrunner.NewService
	launchMissionControl  = missioncontrol.Run
	launchPlainControl    = func(ctx context.Context, cfg plaincontrol.Config) (missioncontrol.Outcome, error) {
		outcome, err := plaincontrol.Run(ctx, cfg)
		if err != nil {
			return missioncontrol.Outcome{}, err
		}
		return missioncontrol.Outcome{
			FinalRun: outcome.FinalRun,
			Aborted:  outcome.Aborted,
		}, nil
	}
	runConfirmationInput io.Reader = os.Stdin
	newRunID                       = defaultRunID
	shouldConfirmRun               = func(out io.Writer) bool {
		fdWriter, ok := out.(interface{ Fd() uintptr })
		if !ok {
			return false
		}
		return term.IsTerminal(fdWriter.Fd()) && term.IsTerminal(os.Stdin.Fd())
	}
	launchRunConfirmation = runConfirmationTUI
)

const (
	defaultLocalProjectID = "proj_local"
	defaultLocalUserID    = "user_local"
)

func (a *App) runRun(ctx context.Context, args []string) error {
	if err := validatePrivateEnvArguments(args); err != nil {
		return err
	}
	fs := newFlagSet("run", a.stderr)

	var suitePaths suiteFlag
	fs.Var(&suitePaths, "suite", "suite path or remote spec; repeatable")
	selectionPath := singleValueFlag{name: "selection"}
	selectionSet := singleValueFlag{name: "set"}
	fs.Var(&selectionPath, "selection", "selection pack path; pair with --set (use repeated --suite selection::... for multiple)")
	fs.Var(&selectionSet, "set", "selection set name; pair with --selection")
	agentConfigPath := fs.String("agent-config", "", "agent config directory path")
	evalPath := fs.String("eval", "", "eval config file path")

	outputDir := fs.String("output", "", "exact output run directory path")
	runName := fs.String("name", "", "run name")
	resumeFromDir := fs.String("resume-from", "", "source run directory path to resume from")
	resumeModeValue := fs.String("resume-mode", string(runnerapi.DefaultResumeMode()), "resume behavior: resume|retry-failed (resume reruns infra_failed only)")

	agentServerBinary := fs.String("agent-server-binary", "", "exact agent-server binary path on host (default embedded payloads)")
	dockerBinary := fs.String("docker-binary", "docker", "docker CLI binary path")
	dockerContext := fs.String("docker-context", "", "Docker context for execution and resource monitoring")
	cacheRoot := fs.String("cache-dir", "", "suite and embedded binary cache directory")
	scratchRoot := fs.String("scratch-dir", "", "temporary build and run files directory")
	imageArchiveDir := fs.String("image-archive-dir", "", "Docker image archive directory")
	volumeRoot := fs.String("volume-root", "", "shared dependency cache volume directory")
	authMode := fs.String("auth-mode", "", "auth_json|codex_api_key|openai_api_key|codex_access_token (default legacy selection)")
	authFilePath := fs.String("auth-file-path", "", "override local OAuth credential file path for the selected agent")
	nonInteractive := fs.Bool("non-interactive", false, "skip Mission Control TUI and print plain progress logs")
	exitOnComplete := fs.Bool("exit-on-complete", false, "exit immediately when an interactive run reaches a terminal state")
	pruneBuiltImage := fs.Int("prune-built-image", 0, "enable lazy-built cleanup and globally prune all unused Docker images from the selected daemon every N completed executed instances (0 disables)")
	dryRun := fs.Bool("dry-run", false, "skip agent execution but still run case tests on the pristine workspace")
	oracleRun := fs.Bool("oracle-run", false, "skip agent execution, apply oracle/solve.sh, then run case tests")

	runTimeout := fs.Duration("run-timeout", 0, "timeout waiting for run completion")
	targetPlatformRaw := fs.String("target-platform", "", "Docker target: auto|linux/arm64|linux/amd64")
	agentDeadline := fs.Int("agent-deadline-seconds", 0, "agent execution deadline in seconds (0 disables)")
	observedInput := fs.Int64("observed-input-tokens", 0, "stop after observed cumulative input tokens; overshoot is possible (0 disables)")
	observedOutput := fs.Int64("observed-output-tokens", 0, "stop after observed cumulative output tokens; overshoot is possible (0 disables)")
	observedTotal := fs.Int64("observed-total-tokens", 0, "stop after observed cumulative total tokens; overshoot is possible (0 disables)")
	executionProfile := fs.String("execution-profile", "", "Codex execution profile: ordinary|clean")
	codexVersion := fs.String("codex-version", "", "requested Codex CLI version (clean requires an exact version)")
	var agentEnv envFlag
	var agentBinds bindFlag
	fs.Var(&agentEnv, "agent-env", "agent-server container env var in KEY=VALUE form; repeatable")
	fs.Var(&agentBinds, "agent-bind", "agent-server container bind mount in HOST_PATH=CONTAINER_PATH form; repeatable")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments for run")
	}
	suitePaths, err := appendSelectionShorthand(suitePaths, selectionPath, selectionSet)
	if err != nil {
		return err
	}
	targetPlatform, err := platform.ParseTarget(*targetPlatformRaw)
	if err != nil {
		return fmt.Errorf("--target-platform: %w", err)
	}
	budget, err := runAgentBudget(*agentDeadline, *observedInput, *observedOutput, *observedTotal)
	if err != nil {
		return err
	}
	profile := strings.TrimSpace(*executionProfile)
	if profile != "" && profile != "ordinary" && profile != "clean" {
		return fmt.Errorf("--execution-profile must be ordinary or clean")
	}
	if flagWasSet(fs, "codex-version") && strings.TrimSpace(*codexVersion) == "" {
		return fmt.Errorf("--codex-version must not be empty")
	}
	if err := validateAuthMode(*authMode); err != nil {
		return err
	}
	suitePath := suitePaths.first()
	executionMode, err := resolveExecutionMode(*dryRun, *oracleRun)
	if err != nil {
		return err
	}
	if err := validateRunSourceFlags(*resumeFromDir, suitePath, *agentConfigPath, *evalPath); err != nil {
		return err
	}
	sourceMode, err := classifyRunSourceMode(*resumeFromDir, suitePath, *agentConfigPath, *evalPath)
	if err != nil {
		return err
	}
	if err := validateExactResumeControlOverrides(sourceMode, visitedBundleControlFlags(fs)); err != nil {
		return err
	}
	if err := validateExecutionModeForRunSource(*resumeFromDir, suitePath, *agentConfigPath, *evalPath, executionMode); err != nil {
		return err
	}
	runID, err := newRunID()
	if err != nil {
		return err
	}
	resolvedOutputDir, err := resolveOutputDir(*outputDir, runID)
	if err != nil {
		return err
	}
	resolvedResumeFromDir, err := resolveResumeFromDir(*resumeFromDir)
	if err != nil {
		return err
	}
	if err := validateRunDirRelationship(resolvedOutputDir, resolvedResumeFromDir); err != nil {
		return err
	}
	if strings.TrimSpace(*dockerBinary) == "" {
		return fmt.Errorf("--docker-binary must not be empty")
	}
	if *pruneBuiltImage < 0 {
		return fmt.Errorf("--prune-built-image must be >= 0")
	}
	if *pruneBuiltImage > 0 && strings.TrimSpace(*dockerContext) != "" {
		return fmt.Errorf("--prune-built-image cannot be combined with --docker-context; global pruning does not support context selection")
	}
	resolvedSuite, err := a.resolveRunSuites(ctx, runSuiteSelection{Paths: suitePaths, CacheRoot: *cacheRoot, Mode: executionMode, NonInteractive: *nonInteractive})
	if err != nil {
		return err
	}
	if *pruneBuiltImage > 0 {
		fmt.Fprintf(
			a.stderr,
			"warning: --prune-built-image=%d enables lazy-built cleanup and runs `docker image prune -a -f` after every %d completed executed instances and once at run end; this removes all unused images from the selected Docker daemon, not just eval-owned images\n",
			*pruneBuiltImage,
			*pruneBuiltImage,
		)
	}
	resumeMode, err := resolveResumeMode(resolvedResumeFromDir, *resumeModeValue)
	if err != nil {
		return err
	}
	resolvedAgentServerBinary, agentServerBinaryProvider, err := resolveAgentServerBinaryWithCache(*agentServerBinary, *cacheRoot)
	if err != nil {
		return err
	}

	prepared, err := a.prepareRunBundle(ctx, runBundleInput{
		SuitePath:        resolvedSuite.LocalPath,
		SuiteGit:         resolvedSuite.SuiteGit,
		PreparedSuites:   resolvedSuite.PreparedSuites,
		AgentConfigPath:  *agentConfigPath,
		EvalPath:         *evalPath,
		ExecutionMode:    executionMode,
		ResumeFromDir:    resolvedResumeFromDir,
		NonInteractive:   *nonInteractive,
		TargetPlatform:   targetPlatform,
		AgentBudget:      budget,
		ExecutionProfile: profile,
		CodexVersion:     strings.TrimSpace(*codexVersion),
		AuthMode:         *authMode,
		AuthFilePath:     *authFilePath,
	}, resumeMode)
	if err != nil {
		return err
	}
	bundle := prepared.Bundle
	selectedAuthMode, err := runAuthSelection(bundle, *authMode, *authFilePath)
	if err != nil {
		return err
	}

	request := localRunRequest{
		Executor: localexecutor.Config{
			AgentServerBinary:         resolvedAgentServerBinary,
			AgentServerBinaryProvider: agentServerBinaryProvider,
			DockerBinary:              *dockerBinary,
			DockerContext:             strings.TrimSpace(*dockerContext),
			AuthMode:                  selectedAuthMode,
			ScratchRoot:               strings.TrimSpace(*scratchRoot),
			ImageArchiveDir:           strings.TrimSpace(*imageArchiveDir),
			VolumeRoot:                strings.TrimSpace(*volumeRoot),
			Env:                       agentEnv.Clone(),
			Binds:                     agentBinds.Clone(),
			AuthFileOverridePath:      strings.TrimSpace(*authFilePath),
			CleanupBuiltImages:        *pruneBuiltImage > 0,
			TargetPlatform:            bundle.ResolvedSnapshot.Execution.TargetPlatform,
		},
		Submit: runnerapi.SubmitInput{
			RunID: runID, OutputDir: resolvedOutputDir,
			ProjectID: defaultLocalProjectID, CreatedByUser: defaultLocalUserID,
			Name: *runName, Bundle: bundle, ResumeFromDir: resolvedResumeFromDir,
			ResumeMode: resumeMode, ResumeBundlePolicy: prepared.ResumeBundlePolicy,
		},
		PruneEvery: *pruneBuiltImage, NonInteractive: *nonInteractive,
		ExitOnComplete: *exitOnComplete, Timeout: *runTimeout,
		CustomBindInventoryKnown: true,
	}
	if err := a.confirmRunRequest(prepared, request); err != nil {
		return err
	}
	return a.executeLocalRun(ctx, request)
}
