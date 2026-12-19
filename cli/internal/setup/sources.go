package setup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/remotesuite"
	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
)

type sourceResolution struct {
	raw        wizard.Basics
	normalized wizard.Basics
	report     func(string, string)
}

func (s *Session) resolveSuiteInputs(ctx context.Context, request sourceResolution) ([]compiler.SuiteInput, []string, error) {
	inputs := make([]compiler.SuiteInput, 0, len(request.normalized.Suites))
	paths := make([]string, 0, len(request.normalized.Suites))
	for index, source := range request.normalized.Suites {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		request.report("Suites", fmt.Sprintf("Resolving suite %d of %d", index+1, len(request.normalized.Suites)))
		rawSource := request.raw.Suites[index]
		if selections.IsSelectionSource(source) {
			materialized, err := s.config.MaterializeSelection(ctx, selections.MaterializeInput{Source: rawSource, CacheRoot: request.normalized.CacheRoot})
			if err != nil {
				return nil, nil, selectionSourceError(rawSource, err)
			}
			if len(materialized.Suites) == 0 {
				return nil, nil, &PathError{Resource: ResourceSelection, RawPath: rawSource, SuggestedRecovery: RecoveryImport, Detail: "selection contains no materialized suites"}
			}
			lock := materialized.Lock
			for _, suite := range materialized.Suites {
				inputs = append(inputs, compiler.SuiteInput{Path: suite.Path, Git: suite.Git, Selection: &lock, SelectionRoot: materialized.Root})
				paths = append(paths, suite.Path)
			}
			continue
		}
		if remotesuite.IsRemoteSuite(source) {
			resolved, err := remotesuite.Resolve(ctx, remotesuite.ResolveInput{Suite: source, CacheRoot: request.normalized.CacheRoot})
			if err != nil {
				return nil, nil, &PathError{Resource: ResourceSuite, RawPath: rawSource, ResolvedPath: source, SuggestedRecovery: RecoveryRetry, Detail: "resolve remote suite", Err: err}
			}
			inputs = append(inputs, compiler.SuiteInput{Path: resolved.LocalPath, Git: resolved.SuiteGit})
			paths = append(paths, resolved.LocalPath)
			continue
		}
		if err := preflightLocalSuite(rawSource, source); err != nil {
			return nil, nil, err
		}
		inputs = append(inputs, compiler.SuiteInput{Path: source})
		paths = append(paths, source)
	}
	return inputs, paths, nil
}

func preflightLocalSuite(rawPath, resolvedPath string) error {
	info, err := os.Stat(resolvedPath)
	if err != nil {
		return &PathError{Resource: ResourceSuite, RawPath: rawPath, ResolvedPath: resolvedPath, SuggestedRecovery: RecoveryChooseSuite, Detail: "selected suite directory is unavailable", Err: err}
	}
	if !info.IsDir() {
		return &PathError{Resource: ResourceSuite, RawPath: rawPath, ResolvedPath: resolvedPath, SuggestedRecovery: RecoveryChooseSuite, Detail: "selected suite path is not a directory"}
	}
	for _, required := range []struct {
		path      string
		directory bool
	}{
		{path: "suite.toml"},
		{path: "cases", directory: true},
	} {
		path := filepath.Join(resolvedPath, required.path)
		info, err := os.Stat(path)
		if err != nil {
			return &PathError{Resource: ResourceSuite, RawPath: rawPath, ResolvedPath: resolvedPath, SuggestedRecovery: RecoveryChooseSuite, Detail: fmt.Sprintf("selected suite must contain %s", required.path), Err: err}
		}
		if required.directory != info.IsDir() {
			return &PathError{Resource: ResourceSuite, RawPath: rawPath, ResolvedPath: resolvedPath, SuggestedRecovery: RecoveryChooseSuite, Detail: fmt.Sprintf("selected suite has invalid %s", required.path)}
		}
	}
	return nil
}

func selectionSourceError(rawSource string, err error) error {
	rawPath := rawSource
	resolvedPath := ""
	recovery := RecoveryImport
	var validation *selections.ValidationError
	if errors.As(err, &validation) {
		if validation.RawPath != "" {
			rawPath = validation.RawPath
		}
		resolvedPath = validation.ResolvedPath
		if validation.Code == selections.ErrUnknownSet {
			recovery = RecoveryChooseSet
		}
	}
	var materialization *selections.MaterializationError
	if errors.As(err, &materialization) {
		if materialization.RawPath != "" {
			rawPath = materialization.RawPath
		}
		if materialization.ResolvedPath != "" {
			resolvedPath = materialization.ResolvedPath
		}
	}
	if resolvedPath == "" {
		pathContext, pathErr := selections.ResolveSourcePath(rawSource)
		if pathErr == nil {
			rawPath = pathContext.RawPath
			resolvedPath = pathContext.ResolvedPath
		}
	}
	return &PathError{Resource: ResourceSelection, RawPath: rawPath, ResolvedPath: resolvedPath, SuggestedRecovery: recovery, Detail: strings.TrimSpace(err.Error()), Err: err}
}
