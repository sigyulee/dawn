package app

import (
	"context"
	"fmt"
	"strings"

	"dawn.local/dawn/cli/internal/agentserverembed"
	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/remotesuite"
	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

var newCachedAgentServerProvider = func(root string) (localexecutor.AgentServerBinaryProvider, error) {
	return agentserverembed.NewProviderWithCacheRoot(root)
}

var (
	materializeRunSelection = selections.Materialize
	prepareRunSuiteInputs   = compiler.PrepareSuites
)

type runSuiteSelection struct {
	Paths          []string
	CacheRoot      string
	Mode           runbundle.ExecutionMode
	NonInteractive bool
}

func (a *App) resolveRunSuites(ctx context.Context, selection runSuiteSelection) (resolvedSuiteInput, error) {
	if len(selection.Paths) == 0 {
		return resolvedSuiteInput{}, nil
	}
	inputs := make([]compiler.SuiteInput, 0, len(selection.Paths))
	var first resolvedSuiteInput
	requiresPrepared := false
	for i, path := range selection.Paths {
		if err := ctx.Err(); err != nil {
			return resolvedSuiteInput{}, err
		}
		if selections.IsSelectionSource(path) {
			normalized, err := selections.NormalizeSource(path)
			if err != nil {
				return resolvedSuiteInput{}, err
			}
			materialized, err := materializeRunSelection(ctx, selections.MaterializeInput{Source: normalized, CacheRoot: selection.CacheRoot})
			if err != nil {
				return resolvedSuiteInput{}, err
			}
			if len(materialized.Suites) == 0 {
				return resolvedSuiteInput{}, fmt.Errorf("selection source %q contains no materialized suites", path)
			}
			lock := materialized.Lock
			for _, suite := range materialized.Suites {
				inputs = append(inputs, compiler.SuiteInput{Path: suite.Path, Git: suite.Git, Selection: &lock, SelectionRoot: materialized.Root})
			}
			if i == 0 {
				first.LocalPath = materialized.Suites[0].Path
			}
			requiresPrepared = true
			continue
		}
		resolved, err := a.resolveSuiteWithCache(ctx, remotesuite.ResolveInput{Suite: path, CacheRoot: selection.CacheRoot})
		if err != nil {
			return resolvedSuiteInput{}, err
		}
		if i == 0 {
			first = resolved
		}
		inputs = append(inputs, compiler.SuiteInput{Path: resolved.LocalPath, Git: resolved.SuiteGit})
	}
	if len(inputs) == 1 && !requiresPrepared {
		return first, nil
	}
	progress := newCompileProgressReporter(a.stdout, a.stderr, selection.NonInteractive)
	prepared, err := prepareRunSuiteInputs(inputs, selection.Mode, progress.Update)
	progress.Finish(err == nil)
	if err != nil {
		return resolvedSuiteInput{}, fmt.Errorf("prepare suites: %w", err)
	}
	return resolvedSuiteInput{LocalPath: first.LocalPath, PreparedSuites: &prepared}, nil
}

func resolveAgentServerBinaryWithCache(raw, cacheRoot string) (string, localexecutor.AgentServerBinaryProvider, error) {
	if strings.TrimSpace(cacheRoot) == "" || strings.TrimSpace(raw) != "" {
		return resolveAgentServerBinary(raw)
	}
	provider, err := newCachedAgentServerProvider(strings.TrimSpace(cacheRoot))
	if err != nil {
		return "", nil, fmt.Errorf("resolve embedded agent-server provider: %w", err)
	}
	return "", provider, nil
}
