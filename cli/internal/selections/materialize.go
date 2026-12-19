package selections

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dawn.local/dawn/cli/internal/sourcehash"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

const selectionLockFilename = "selection.lock.json"

// Materialize copies selected committed source bytes without executing them.
func Materialize(ctx context.Context, input MaterializeInput) (result MaterializedSelection, resultErr error) {
	var packPath SourcePathContext
	defer func() {
		resultErr = attachMaterializationPath(resultErr, packPath)
	}()
	if err := ctx.Err(); err != nil {
		return MaterializedSelection{}, err
	}
	selection, err := Select(strings.TrimSpace(input.Source))
	if err != nil {
		return MaterializedSelection{}, err
	}
	packPath, err = ResolveSourcePath(input.Source)
	if err != nil {
		return MaterializedSelection{}, err
	}
	if err := validateSelectionLayout(selection); err != nil {
		return MaterializedSelection{}, err
	}
	cacheRoot, err := resolveCacheRoot(input.CacheRoot)
	if err != nil {
		return MaterializedSelection{}, err
	}
	input.CacheRoot = cacheRoot
	manifestSHA256, err := selectedManifestHash(selection)
	if err != nil {
		return MaterializedSelection{}, err
	}
	destination := filepath.Join(cacheRoot, ".selections", manifestSHA256+"-"+selection.Set.Name)
	lookup := cacheLookup{root: destination, selection: selection, manifestSHA256: manifestSHA256}
	cached, cacheFound, err := loadMaterializedCache(ctx, lookup)
	if err != nil {
		return MaterializedSelection{}, err
	}

	sourceSuites, cleanupSource, err := resolveSourceSuites(ctx, input, selection)
	if err != nil {
		return MaterializedSelection{}, err
	}
	defer cleanupSource()
	for suite, cases := range selectedCaseMap(selection) {
		if err := validateSelectedSourceSuite(sourceSuites[suite].root, suite, cases); err != nil {
			return MaterializedSelection{}, err
		}
	}
	if err := validateEvidenceFiles(ctx, selection, sourceSuites); err != nil {
		return MaterializedSelection{}, err
	}
	stageInput := stageMaterialization{selection: selection, sourceSuites: sourceSuites, manifestSHA256: manifestSHA256}
	if cacheFound {
		if err := verifyCachedAuthority(ctx, cached, stageInput); err != nil {
			return MaterializedSelection{}, err
		}
		return cached, nil
	}

	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return MaterializedSelection{}, fmt.Errorf("create selection cache root: %w", err)
	}
	release, err := acquireMaterializationLock(ctx, destination+".lock")
	if err != nil {
		return MaterializedSelection{}, err
	}
	defer release()
	if cached, found, err := loadMaterializedCache(ctx, lookup); err != nil {
		return MaterializedSelection{}, err
	} else if found {
		if err := verifyCachedAuthority(ctx, cached, stageInput); err != nil {
			return MaterializedSelection{}, err
		}
		return cached, nil
	}
	stage, err := os.MkdirTemp(parent, ".selection-stage-")
	if err != nil {
		return MaterializedSelection{}, fmt.Errorf("create selection staging directory: %w", err)
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(stage)
		}
	}()

	stageInput.stage = stage
	lock, err := materializeSelectionStage(ctx, stageInput)
	if err != nil {
		return MaterializedSelection{}, err
	}
	if err := writeSelectionLock(filepath.Join(stage, selectionLockFilename), lock); err != nil {
		return MaterializedSelection{}, err
	}
	if err := ctx.Err(); err != nil {
		return MaterializedSelection{}, err
	}
	if err := os.Rename(stage, destination); err != nil {
		return MaterializedSelection{}, fmt.Errorf("publish materialized selection: %w", err)
	}
	published = true
	return materializedResult(resultInput{root: destination, selection: selection, lock: lock}), nil
}

type stageMaterialization struct {
	stage          string
	selection      Selection
	sourceSuites   map[string]sourceSuite
	manifestSHA256 string
}

func materializeSelectionStage(ctx context.Context, input stageMaterialization) (runbundle.SelectionLock, error) {
	caseIDsBySuite := orderedCaseIDsBySuite(input.selection)
	for _, suite := range selectedSuiteNames(input.selection) {
		copyInput := copySuiteInput{source: input.sourceSuites[suite].root, destination: filepath.Join(input.stage, "suites", filepath.FromSlash(suite)), caseIDs: caseIDsBySuite[suite]}
		if err := copySelectedSuite(ctx, copyInput); err != nil {
			return runbundle.SelectionLock{}, err
		}
	}
	return buildSelectionLock(ctx, selectionLockBuild{stage: input.stage, selection: input.selection, manifestSHA256: input.manifestSHA256})
}

func attachMaterializationPath(err error, sourcePath SourcePathContext) error {
	if err == nil || sourcePath.ResolvedPath == "" {
		return err
	}
	var materializationError *MaterializationError
	if !errors.As(err, &materializationError) {
		return err
	}
	copy := *materializationError
	if copy.RawPath == "" {
		copy.RawPath = sourcePath.RawPath
	}
	if copy.ResolvedPath == "" {
		copy.ResolvedPath = sourcePath.ResolvedPath
	}
	return &copy
}

func resolveCacheRoot(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", &MaterializationError{Code: ErrMissingSuite, Detail: "selection cache root is required"}
	}
	resolved, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("resolve selection cache root: %w", err)
	}
	return filepath.Clean(resolved), nil
}

func selectedManifestHash(selection Selection) (string, error) {
	identity := struct {
		Manifest Manifest   `json:"manifest"`
		Set      SetSummary `json:"set"`
		Tasks    []Task     `json:"tasks"`
	}{Manifest: selection.Manifest, Set: selection.Set, Tasks: selection.Tasks}
	body, err := json.Marshal(identity)
	if err != nil {
		return "", fmt.Errorf("encode selected manifest identity: %w", err)
	}
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:]), nil
}

func orderedCaseIDsBySuite(selection Selection) map[string][]string {
	result := make(map[string][]string)
	for _, task := range selection.Tasks {
		result[task.Suite] = append(result[task.Suite], task.ID)
	}
	return result
}

type selectionLockBuild struct {
	stage          string
	selection      Selection
	manifestSHA256 string
}

func buildSelectionLock(ctx context.Context, input selectionLockBuild) (runbundle.SelectionLock, error) {
	cases := make([]runbundle.SelectionCase, 0, len(input.selection.Tasks))
	for _, task := range input.selection.Tasks {
		digest, err := sourcehash.Tree(ctx, filepath.Join(input.stage, "suites", filepath.FromSlash(task.Suite), "cases", task.ID))
		if err != nil {
			return runbundle.SelectionLock{}, fmt.Errorf("hash selected case %s/%s: %w", task.Suite, task.ID, err)
		}
		cases = append(cases, runbundle.SelectionCase{Suite: task.Suite, CaseID: task.ID, ContentSHA256: digest})
	}
	selectedContentSHA256, err := sourcehash.Tree(ctx, filepath.Join(input.stage, "suites"))
	if err != nil {
		return runbundle.SelectionLock{}, fmt.Errorf("hash selected content: %w", err)
	}
	lock := runbundle.SelectionLock{
		SchemaVersion: runbundle.SelectionLockSchemaVersionV1,
		Name:          input.selection.Manifest.Name, SetName: input.selection.Set.Name,
		Source:         runbundle.SourceProvenance{Kind: runbundle.SourceProvenanceGit, RepositoryURL: repositoryURL(input.selection.Manifest.Source.Repository), Revision: strings.ToLower(input.selection.Manifest.Source.Commit)},
		ManifestSHA256: input.manifestSHA256, SelectedContentSHA256: selectedContentSHA256, Cases: cases,
	}
	if err := runbundle.ValidateSelectionLock(lock); err != nil {
		return runbundle.SelectionLock{}, fmt.Errorf("validate selection lock: %w", err)
	}
	return lock, nil
}

func writeSelectionLock(path string, lock runbundle.SelectionLock) error {
	body, err := json.MarshalIndent(lock, "", "  ")
	if err != nil {
		return fmt.Errorf("encode selection lock: %w", err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0o600); err != nil {
		return fmt.Errorf("write selection lock: %w", err)
	}
	return nil
}

func acquireMaterializationLock(ctx context.Context, path string) (func(), error) {
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	timeout := time.NewTimer(30 * time.Second)
	defer timeout.Stop()
	for {
		if err := os.Mkdir(path, 0o700); err == nil {
			return func() { os.Remove(path) }, nil
		} else if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("acquire selection cache lock: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeout.C:
			return nil, &MaterializationError{Code: ErrStaleCache, Path: path, Detail: "timed out waiting for selection cache lock"}
		case <-poll.C:
		}
	}
}
