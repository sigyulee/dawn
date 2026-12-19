package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"dawn.local/dawn/cli/internal/agentserverembed"
	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/setup"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"github.com/charmbracelet/x/term"
)

type setupSession interface {
	Defaults() wizard.Draft
	Prepare(context.Context, wizard.Basics, func(wizard.Progress)) (wizard.Prepared, error)
	Build(context.Context, wizard.Result) (setup.PreparedRun, error)
	SaveDefaults(wizard.Draft) error
}

var (
	newSetupSession         = func(cfg setup.Config) (setupSession, error) { return setup.New(cfg) }
	launchSetupWizard       = wizard.Run
	listSetupDockerContexts = dockerContextNames
	builtinAgentDefinitions = agentserverembed.Definitions
	wizardTerminal          = func(out io.Writer) bool {
		file, ok := out.(interface{ Fd() uintptr })
		return ok && term.IsTerminal(file.Fd()) && term.IsTerminal(os.Stdin.Fd())
	}
)

func (a *App) runStart(ctx context.Context, args []string) error {
	fs := newFlagSet("start", a.stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments for start")
	}
	if !wizardTerminal(a.stdout) {
		return fmt.Errorf("dawn start requires an interactive terminal; use dawn run --non-interactive for scripted runs")
	}
	home := strings.TrimSpace(os.Getenv("DAWN_HOME"))
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolve home: %w", err)
		}
		home = filepath.Join(userHome, ".dawn")
	}
	home, err := resolveSetupPath(home)
	if err != nil {
		return err
	}
	definition := strings.TrimSpace(os.Getenv("DAWN_AGENT_DEFINITION"))
	if definition == "" {
		root, err := builtinAgentDefinitions(filepath.Join(home, "cache"))
		if err != nil {
			return err
		}
		definition = filepath.Join(root, "codex")
	} else {
		definition, err = resolveSetupPath(definition)
		if err != nil {
			return err
		}
	}
	session, err := newSetupSession(setup.Config{Home: home, DefinitionPath: definition, DockerBinary: "docker"})
	if err != nil {
		return err
	}
	configureTUIRenderer(a.stdout)
	result, err := launchSetupWizard(ctx, setupWizardConfig(session))
	if errors.Is(err, wizard.ErrCancelled) {
		return nil
	}
	if err != nil {
		return err
	}
	prepared, err := session.Build(ctx, result)
	if err != nil {
		return fmt.Errorf("build prepared run: %w", err)
	}
	cacheRoot, err := resolveSetupPath(prepared.CacheRoot)
	if err != nil {
		return err
	}
	prepared.Executor.AgentServerBinaryProvider, err = newCachedAgentServerProvider(cacheRoot)
	if err != nil {
		return fmt.Errorf("resolve embedded agent-server provider: %w", err)
	}
	runID, err := newRunID()
	if err != nil {
		return err
	}
	outputDir, err := resolveOutputDir(filepath.Join(prepared.OutputRoot, runID), runID)
	if err != nil {
		return err
	}
	saved := result.Draft
	if saved.AuthMode != wizard.AuthFile {
		saved.AuthValue = ""
	}
	if err := session.SaveDefaults(saved); err != nil {
		return err
	}
	return a.executeLocalRun(ctx, localRunRequest{
		Executor:                 prepared.Executor,
		Submit:                   runnerapi.SubmitInput{RunID: runID, OutputDir: outputDir, ProjectID: defaultLocalProjectID, CreatedByUser: defaultLocalUserID, Name: prepared.Name, Bundle: prepared.Bundle, ResumeMode: runnerapi.DefaultResumeMode(), ResumeBundlePolicy: runnerapi.ResumeBundlePolicyExact},
		CustomBindInventoryKnown: true,
		PreparationTimings:       prepared.PreparationTimings,
	})
}

type setupStorageInspector interface {
	InspectStorage(wizard.Basics) (setup.StorageInspection, error)
}

func setupWizardConfig(session setupSession) wizard.Config {
	config := wizard.Config{
		Defaults: session.Defaults(),
		Prepare: func(ctx context.Context, basics wizard.Basics, emit func(wizard.Progress)) (wizard.Prepared, error) {
			prepared, err := session.Prepare(ctx, basics, emit)
			return prepared, adaptSetupPathError(err)
		},
		InspectSelection: func(path string) (wizard.SelectionPack, error) {
			inspection, err := selections.Inspect(path)
			if err != nil {
				return wizard.SelectionPack{}, err
			}
			sets := make([]wizard.SelectionSet, 0, len(inspection.Manifest.Sets))
			for _, set := range inspection.Manifest.Sets {
				sets = append(sets, wizard.SelectionSet{Name: set.Name, TaskCount: set.TaskCount, Purpose: set.Purpose})
			}
			return wizard.SelectionPack{Path: path, Name: inspection.Manifest.Name, Sets: sets}, nil
		},
		ListDockerContexts: func(ctx context.Context) ([]string, error) {
			return listSetupDockerContexts(ctx, "docker")
		},
	}
	if inspector, ok := session.(setupStorageInspector); ok {
		config.InspectStorage = func(basics wizard.Basics) (wizard.StorageInspection, error) {
			inspection, err := inspector.InspectStorage(basics)
			if err != nil {
				return wizard.StorageInspection{}, adaptSetupPathError(err)
			}
			return adaptStorageInspection(inspection), nil
		}
	}
	return config
}

func adaptStorageInspection(inspection setup.StorageInspection) wizard.StorageInspection {
	adapt := func(paths []setup.StoragePath) []wizard.StoragePath {
		result := make([]wizard.StoragePath, 0, len(paths))
		for _, path := range paths {
			result = append(result, wizard.StoragePath{Field: string(path.Role), RawPath: path.RawPath, ResolvedPath: path.ResolvedPath})
		}
		return result
	}
	return wizard.StorageInspection{Paths: adapt(inspection.Paths), Missing: adapt(inspection.Missing)}
}

func adaptSetupPathError(err error) error {
	var pathError *setup.PathError
	if !errors.As(err, &pathError) {
		return err
	}
	return &wizard.PathError{
		Field: string(pathError.Resource), RawPath: pathError.RawPath, ResolvedPath: pathError.ResolvedPath,
		Recovery: wizard.RecoveryKind(pathError.SuggestedRecovery), Detail: pathError.Detail, Err: pathError.Err,
	}
}

func dockerContextNames(ctx context.Context, binary string) ([]string, error) {
	output, err := exec.CommandContext(ctx, binary, "context", "ls", "--format", "{{.Name}}").Output()
	if err != nil {
		return nil, fmt.Errorf("list Docker contexts: %w", err)
	}
	seen := make(map[string]struct{})
	contexts := make([]string, 0)
	for _, line := range strings.Split(string(output), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		contexts = append(contexts, name)
	}
	if len(contexts) == 0 {
		return nil, fmt.Errorf("Docker returned no context names")
	}
	return contexts, nil
}

func resolveSetupPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("setup storage path must not be empty")
	}
	value := raw
	if value == "~" || strings.HasPrefix(value, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if value == "~" {
			value = home
		} else {
			value = filepath.Join(home, strings.TrimPrefix(value, "~/"))
		}
	}
	return filepath.Abs(value)
}
