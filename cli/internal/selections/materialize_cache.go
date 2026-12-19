package selections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dawn.local/dawn/cli/internal/sourcehash"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

type cacheLookup struct {
	root           string
	selection      Selection
	manifestSHA256 string
}

type resultInput struct {
	root      string
	selection Selection
	lock      runbundle.SelectionLock
	cacheHit  bool
}

func loadMaterializedCache(ctx context.Context, lookup cacheLookup) (MaterializedSelection, bool, error) {
	root, selection, manifestSHA256 := lookup.root, lookup.selection, lookup.manifestSHA256
	info, err := os.Stat(root)
	if errors.Is(err, os.ErrNotExist) {
		return MaterializedSelection{}, false, nil
	}
	if err != nil {
		return MaterializedSelection{}, false, fmt.Errorf("inspect selection cache: %w", err)
	}
	if !info.IsDir() {
		return MaterializedSelection{}, false, staleCacheError(root, "cache path is not a directory", nil)
	}
	lockPath := filepath.Join(root, selectionLockFilename)
	lockInfo, err := os.Lstat(lockPath)
	if err != nil || !lockInfo.Mode().IsRegular() || lockInfo.Size() > 16<<20 {
		return MaterializedSelection{}, false, staleCacheError(root, "selection lock is missing, unsafe, or too large", err)
	}
	file, err := os.Open(lockPath)
	if err != nil {
		return MaterializedSelection{}, false, staleCacheError(root, "selection lock is unreadable", err)
	}
	body, readErr := io.ReadAll(io.LimitReader(file, (16<<20)+1))
	err = errors.Join(readErr, file.Close())
	if err != nil || len(body) > 16<<20 {
		return MaterializedSelection{}, false, staleCacheError(root, "selection lock is unreadable or too large", err)
	}
	var lock runbundle.SelectionLock
	if err := json.Unmarshal(body, &lock); err != nil {
		return MaterializedSelection{}, false, staleCacheError(root, "selection lock is malformed", err)
	}
	if err := runbundle.ValidateSelectionLock(lock); err != nil {
		return MaterializedSelection{}, false, staleCacheError(root, "selection lock is invalid", err)
	}
	if !lockMatchesSelection(lock, selection, manifestSHA256) {
		return MaterializedSelection{}, false, staleCacheError(root, "selection lock does not match requested manifest and set", nil)
	}
	actual, err := sourcehash.Tree(ctx, filepath.Join(root, "suites"))
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return MaterializedSelection{}, false, err
		}
		return MaterializedSelection{}, false, staleCacheError(root, "cached selected content is unreadable", err)
	}
	if actual != lock.SelectedContentSHA256 {
		return MaterializedSelection{}, false, staleCacheError(root, "cached selected content hash does not match lock", nil)
	}
	for _, selected := range lock.Cases {
		caseDigest, err := sourcehash.Tree(ctx, filepath.Join(root, "suites", filepath.FromSlash(selected.Suite), "cases", selected.CaseID))
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return MaterializedSelection{}, false, err
			}
			return MaterializedSelection{}, false, staleCacheError(root, "cached case content is unreadable", err)
		}
		if caseDigest != selected.ContentSHA256 {
			return MaterializedSelection{}, false, staleCacheError(root, "cached case content does not match lock", err)
		}
	}
	return materializedResult(resultInput{root: root, selection: selection, lock: lock, cacheHit: true}), true, nil
}

func lockMatchesSelection(lock runbundle.SelectionLock, selection Selection, manifestSHA256 string) bool {
	if lock.ManifestSHA256 != manifestSHA256 || lock.SetName != selection.Set.Name || lock.Name != selection.Manifest.Name {
		return false
	}
	expectedSource := runbundle.SourceProvenance{Kind: runbundle.SourceProvenanceGit, RepositoryURL: repositoryURL(selection.Manifest.Source.Repository), Revision: strings.ToLower(selection.Manifest.Source.Commit)}
	if lock.Source != expectedSource {
		return false
	}
	if len(lock.Cases) != len(selection.Tasks) {
		return false
	}
	for index, task := range selection.Tasks {
		if lock.Cases[index].Suite != task.Suite || lock.Cases[index].CaseID != task.ID {
			return false
		}
	}
	return true
}

func materializedResult(input resultInput) MaterializedSelection {
	suites := make([]MaterializedSuite, 0, len(selectedSuiteNames(input.selection)))
	for _, suite := range selectedSuiteNames(input.selection) {
		git := &runbundle.SuiteGitRef{RepoURL: input.lock.Source.RepositoryURL, ResolvedCommit: input.lock.Source.Revision, Subdir: suite}
		suites = append(suites, MaterializedSuite{Name: suite, Path: filepath.Join(input.root, "suites", filepath.FromSlash(suite)), Git: git})
	}
	return MaterializedSelection{Root: input.root, LockPath: filepath.Join(input.root, selectionLockFilename), Suites: suites, Lock: input.lock, CacheHit: input.cacheHit}
}

func staleCacheError(path, detail string, err error) error {
	return &MaterializationError{Code: ErrStaleCache, Path: path, Detail: detail, Err: err}
}

func verifyCachedAuthority(ctx context.Context, cached MaterializedSelection, input stageMaterialization) error {
	stage, err := os.MkdirTemp("", "dawn-selection-authority-")
	if err != nil {
		return fmt.Errorf("stage pinned selection authority: %w", err)
	}
	defer os.RemoveAll(stage)
	input.stage = stage
	expected, err := materializeSelectionStage(ctx, input)
	if err != nil {
		return err
	}
	if !sameSelectionContent(expected, cached.Lock) {
		return staleCacheError(cached.Root, "cached selection does not match pinned source authority", nil)
	}
	return nil
}

func sameSelectionContent(expected, cached runbundle.SelectionLock) bool {
	if expected.Source != cached.Source || expected.ManifestSHA256 != cached.ManifestSHA256 || expected.SelectedContentSHA256 != cached.SelectedContentSHA256 || len(expected.Cases) != len(cached.Cases) {
		return false
	}
	for index := range expected.Cases {
		if expected.Cases[index].Suite != cached.Cases[index].Suite || expected.Cases[index].CaseID != cached.Cases[index].CaseID || expected.Cases[index].ContentSHA256 != cached.Cases[index].ContentSHA256 {
			return false
		}
	}
	return true
}
