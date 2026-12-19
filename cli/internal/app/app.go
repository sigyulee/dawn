package app

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
)

type App struct {
	stdout io.Writer
	stderr io.Writer
}

func New(stdout, stderr io.Writer) *App {
	return &App{stdout: stdout, stderr: stderr}
}

func (a *App) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		if wizardTerminal(a.stdout) {
			return a.runStart(ctx, nil)
		}
		a.printUsage()
		return nil
	}
	if args[0] == "--version" {
		return a.runVersion(args[1:])
	}

	switch args[0] {
	case "help", "-h", "--help":
		a.printUsage()
		return nil
	case "check":
		return a.runCheck(ctx, args[1:])
	case "init":
		return a.runInit(args[1:])
	case "run":
		return a.runRun(ctx, args[1:])
	case "start", "wizard":
		return a.runStart(ctx, args[1:])
	case "history":
		return a.runHistory(ctx, args[1:])
	case "compare":
		return a.runCompare(ctx, args[1:])
	case "suite":
		return a.runSuite(ctx, args[1:])
	case "update":
		return a.runUpdate(ctx, args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func (a *App) runInit(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing init subcommand; expected suite|case|agent-definition|agent-config|eval-config")
	}
	switch args[0] {
	case "suite":
		return a.runInitSuite(args[1:])
	case "case":
		return a.runInitCase(args[1:])
	case "agent-definition":
		return a.runInitAgentDefinition(args[1:])
	case "agent-config":
		return a.runInitAgentConfig(args[1:])
	case "eval-config":
		return a.runInitEvalConfig(args[1:])
	default:
		return fmt.Errorf("unknown init subcommand %q", args[0])
	}
}

func (a *App) printUsage() {
	fmt.Fprintln(a.stdout, strings.TrimSpace(`dawn - Robust, easy agent evals

Global flags:
  dawn --version

Commands:
Guided setup:
  dawn                         Open the guided setup in a terminal
  dawn start                   Choose suites, credentials, storage, and run settings

Preflight command:
  dawn check

Eval run command:
  dawn run --suite <path-or-remote> --agent-config <path> --eval <path-to-eval.toml> [options]
  dawn run --resume-from <run-dir> [options]
  dawn run --resume-from <run-dir> --suite <path-or-remote> --agent-config <path> --eval <path-to-eval.toml> [options]

  Run options:
    --suite <path-or-remote>      Repeat to combine suites under one concurrency limit
    --selection <pack-path>       Selection metadata pack path; pair with --set once
    --set <name>                  Named set from --selection; use repeated --suite selection::... for multiple packs
    --output <path>               Exact output run directory (default ./runs/<run-id>)
    --name <name>                 Run name (default compiled bundle name)
    --resume-from <path>          Resume from source run directory; pass updated suite/agent-config/eval to resume with new inputs
    --resume-mode <mode>          Resume behavior: resume|retry-failed (default resume; resume reruns infra_failed only)
    --non-interactive             Skip Mission Control TUI and print plain progress logs
    --exit-on-complete            Exit immediately when Mission Control reaches a terminal state
    --agent-server-binary <path>  exact agent-server binary path on host (default embedded in dawn)
    --docker-binary <path>        Docker CLI binary (default docker)
    --docker-context <name>       Selected Docker engine context used by execution and monitoring
    --target-platform <platform>  auto|linux/arm64|linux/amd64; explicit foreign target uses emulation
    --auth-mode <mode>            auth_json|codex_api_key|openai_api_key|codex_access_token
    --auth-file-path <path>       Override local OAuth credential file path for the selected agent
    --cache-dir <path>            Suite and embedded binary cache
    --scratch-dir <path>          Temporary build, generated config, and run files
    --image-archive-dir <path>    Optional Docker image backup folder (not daemon storage)
    --volume-root <path>          Package/npm cache volumes shared by case containers
    --prune-built-image <count>   Enable lazy-built cleanup and globally prune all unused Docker images from the selected daemon every N completed executed instances
    --dry-run                     Skip agent execution but still run case tests on the pristine workspace
    --oracle-run                  Skip agent execution, apply oracle/solve.sh, then run case tests
    --agent-env KEY=VALUE         agent-server container env var; repeatable
    --agent-bind HOST=CONTAINER   agent-server bind mount; repeatable
    --execution-profile <name>    Codex profile: ordinary|clean; clean requires auth_json and zero custom binds
    --codex-version <version>     Requested Codex CLI version; clean requires an exact numeric version
    --agent-deadline-seconds <n>  Stop agent execution after N seconds; 0 disables
    --observed-input-tokens <n>   Stop after observed cumulative input tokens; overshoot is possible
    --observed-output-tokens <n>  Stop after observed cumulative output tokens; overshoot is possible
    --observed-total-tokens <n>   Stop after observed cumulative total tokens; unobserved usage is not zero
    --run-timeout <duration>      Wait timeout for run completion (default none)

Run history and objective comparison:
  dawn history [--root <runs-root>] [--json]
  dawn compare <baseline-run-path> <candidate-run-path>... [--format json|csv]

Other commands:
  dawn update
  dawn suite pull --suite <https-git-url|git::https-git-url//subdir>
  dawn init suite --suite <path> [--name <name>]
  dawn init case --suite <suite-path> [--case <case-name>]
  dawn init agent-config --agent-config <path> --definition <path> [--name <name>]
  dawn init eval-config --eval <path> [--name <name>]
  dawn init agent-definition --definition <path> [--name <name>]

Mission-control TUI keys:
  tab              Switch focus between instance list and detail pane
  up/down          Move instances when left focused; scroll logs when right focused
  left/right       Change selected state when right focused
  g/G              Jump to top/bottom in logs
  q                Quit (prompts before terminal state)

Dawn is a modified version of https://github.com/Margin-Lab/evals.
GNU AGPL v3. See LICENSE for copying terms and the disclaimer of warranty.
`))
}

func newFlagSet(name string, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	return fs
}
