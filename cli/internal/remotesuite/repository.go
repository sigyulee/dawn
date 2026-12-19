package remotesuite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dawn.local/dawn/cli/internal/configpaths"
)

const repositoryMetadataSchemaVersion = 1

// PinnedRepositoryInput uses the existing exact GitHub tree suite syntax.
type PinnedRepositoryInput struct {
	Suite     string
	CacheRoot string
}

// PinnedRepositoryResult exposes a verified Git object database without a checkout.
type PinnedRepositoryResult struct {
	GitDir         string
	RepoURL        string
	ResolvedCommit string
	Fetched        bool
}

type objectRepositoryRequest struct {
	repoURL  string
	revision string
	gitDir   string
}

type objectRepositoryRunner interface {
	CheckAvailable(context.Context) error
	FetchObjects(context.Context, objectRepositoryRequest) (string, error)
	ValidateObjects(context.Context, objectRepositoryRequest) error
}

type repositoryMetadata struct {
	SchemaVersion  int       `json:"schema_version"`
	RepoURL        string    `json:"repo_url"`
	ResolvedCommit string    `json:"resolved_commit"`
	FetchedAt      time.Time `json:"fetched_at"`
}

// ResolvePinnedRepository returns one shared object cache for all suites at a commit.
func ResolvePinnedRepository(ctx context.Context, input PinnedRepositoryInput) (PinnedRepositoryResult, error) {
	return New().ResolvePinnedRepository(ctx, input)
}

// ResolvePinnedRepository returns one shared object cache for all suites at a commit.
func (r *Resolver) ResolvePinnedRepository(ctx context.Context, input PinnedRepositoryInput) (PinnedRepositoryResult, error) {
	if err := ctx.Err(); err != nil {
		return PinnedRepositoryResult{}, err
	}
	parsed, err := parseSuite(input.Suite)
	if err != nil {
		return PinnedRepositoryResult{}, err
	}
	if !isLowerHexCommit(parsed.Ref) {
		return PinnedRepositoryResult{}, fmt.Errorf("pinned repository suite URL must contain an exact lowercase 40-character commit")
	}
	root, err := r.repositoryCacheRoot(input.CacheRoot)
	if err != nil {
		return PinnedRepositoryResult{}, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return PinnedRepositoryResult{}, fmt.Errorf("create pinned repository cache root: %w", err)
	}
	cacheDir := filepath.Join(root, requestKey(parsed.RepoURL+"@"+parsed.Ref, "repository-objects"))
	unlock, err := r.acquireLock(ctx, cacheDir+".lock")
	if err != nil {
		return PinnedRepositoryResult{}, err
	}
	defer unlock()
	if result, ok, err := r.loadPinnedRepository(ctx, cacheDir, parsed); err != nil {
		return PinnedRepositoryResult{}, err
	} else if ok {
		return result, nil
	}
	runner := r.objects
	if runner == nil {
		runner = shellGitRunner{binary: "git"}
	}
	if err := runner.CheckAvailable(ctx); err != nil {
		return PinnedRepositoryResult{}, err
	}
	stage, err := os.MkdirTemp(root, ".repository-stage-")
	if err != nil {
		return PinnedRepositoryResult{}, fmt.Errorf("create pinned repository stage: %w", err)
	}
	defer os.RemoveAll(stage)
	entry := filepath.Join(stage, "entry")
	gitDir := filepath.Join(entry, "repository.git")
	request := objectRepositoryRequest{repoURL: parsed.RepoURL, revision: parsed.Ref, gitDir: gitDir}
	resolved, err := runner.FetchObjects(ctx, request)
	if err != nil {
		return PinnedRepositoryResult{}, fmt.Errorf("fetch pinned repository objects: %w", err)
	}
	if resolved != parsed.Ref {
		return PinnedRepositoryResult{}, fmt.Errorf("resolved repository commit %q does not match requested %q", resolved, parsed.Ref)
	}
	if err := runner.ValidateObjects(ctx, request); err != nil {
		return PinnedRepositoryResult{}, fmt.Errorf("validate pinned repository objects: %w", err)
	}
	metadata := repositoryMetadata{SchemaVersion: repositoryMetadataSchemaVersion, RepoURL: parsed.RepoURL, ResolvedCommit: resolved, FetchedAt: r.now()}
	if err := writeRepositoryMetadata(filepath.Join(entry, "metadata.json"), metadata); err != nil {
		return PinnedRepositoryResult{}, err
	}
	if err := replaceDir(cacheDir, entry); err != nil {
		return PinnedRepositoryResult{}, err
	}
	return PinnedRepositoryResult{GitDir: filepath.Join(cacheDir, "repository.git"), RepoURL: parsed.RepoURL, ResolvedCommit: resolved, Fetched: true}, nil
}

func (r *Resolver) repositoryCacheRoot(raw string) (string, error) {
	if strings.TrimSpace(raw) != "" {
		resolved, err := filepath.Abs(raw)
		if err != nil {
			return "", fmt.Errorf("resolve pinned repository cache root: %w", err)
		}
		return filepath.Join(resolved, ".remote-repositories"), nil
	}
	home, err := r.homeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	applicationHome, err := configpaths.FromUserHome(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(applicationHome, "suites", ".remote-repositories"), nil
}

func (r *Resolver) loadPinnedRepository(ctx context.Context, cacheDir string, parsed suiteSpec) (PinnedRepositoryResult, bool, error) {
	metadataPath := filepath.Join(cacheDir, "metadata.json")
	info, err := os.Lstat(metadataPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return PinnedRepositoryResult{}, false, nil
	}
	body, err := os.ReadFile(metadataPath)
	if err != nil {
		return PinnedRepositoryResult{}, false, nil
	}
	var metadata repositoryMetadata
	if err := json.Unmarshal(body, &metadata); err != nil || metadata.SchemaVersion != repositoryMetadataSchemaVersion || metadata.RepoURL != parsed.RepoURL || metadata.ResolvedCommit != parsed.Ref {
		return PinnedRepositoryResult{}, false, nil
	}
	gitDir := filepath.Join(cacheDir, "repository.git")
	runner := r.objects
	if runner == nil {
		runner = shellGitRunner{binary: "git"}
	}
	request := objectRepositoryRequest{repoURL: parsed.RepoURL, revision: parsed.Ref, gitDir: gitDir}
	if err := runner.ValidateObjects(ctx, request); err != nil {
		if ctx.Err() != nil {
			return PinnedRepositoryResult{}, false, ctx.Err()
		}
		return PinnedRepositoryResult{}, false, nil
	}
	return PinnedRepositoryResult{GitDir: gitDir, RepoURL: parsed.RepoURL, ResolvedCommit: parsed.Ref}, true, nil
}

func writeRepositoryMetadata(path string, metadata repositoryMetadata) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create pinned repository metadata parent: %w", err)
	}
	body, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return fmt.Errorf("encode pinned repository metadata: %w", err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0o600); err != nil {
		return fmt.Errorf("write pinned repository metadata: %w", err)
	}
	return nil
}

func (g shellGitRunner) FetchObjects(ctx context.Context, request objectRepositoryRequest) (string, error) {
	if err := os.MkdirAll(request.gitDir, 0o700); err != nil {
		return "", fmt.Errorf("create bare repository: %w", err)
	}
	if err := runGitCommand(ctx, request.gitDir, g.binary, "init", "--bare", "--quiet", "."); err != nil {
		return "", fmt.Errorf("initialize bare repository: %w", err)
	}
	if err := runGitCommand(ctx, request.gitDir, g.binary, "remote", "add", "origin", request.repoURL); err != nil {
		return "", fmt.Errorf("configure pinned repository origin: %w", err)
	}
	if err := runGitCommand(ctx, request.gitDir, g.binary, "config", "remote.origin.promisor", "true"); err != nil {
		return "", fmt.Errorf("configure pinned repository promisor: %w", err)
	}
	if err := runGitCommand(ctx, request.gitDir, g.binary, "config", "remote.origin.partialclonefilter", "blob:none"); err != nil {
		return "", fmt.Errorf("configure pinned repository filter: %w", err)
	}
	if err := fetchFilteredObjects(ctx, request, g.binary); err != nil {
		return "", err
	}
	resolved, err := gitOutput(ctx, request.gitDir, g.binary, "rev-parse", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve pinned repository commit: %w", err)
	}
	resolved = strings.TrimSpace(resolved)
	if err := runGitCommand(ctx, request.gitDir, g.binary, "update-ref", "refs/dawn/source", resolved); err != nil {
		return "", fmt.Errorf("retain pinned repository commit: %w", err)
	}
	return resolved, nil
}

func fetchFilteredObjects(ctx context.Context, request objectRepositoryRequest, binary string) error {
	err := runGitCommand(ctx, request.gitDir, binary, "-c", "protocol.version=2", "fetch", "--depth", "1", "--filter=blob:none", "origin", request.revision)
	if err == nil {
		return nil
	}
	if fallbackErr := runGitCommand(ctx, request.gitDir, binary, "-c", "protocol.version=2", "fetch", "--filter=blob:none", "origin", request.revision); fallbackErr != nil {
		return fmt.Errorf("fetch filtered pinned repository objects: %v (fallback failed: %w)", err, fallbackErr)
	}
	return nil
}

func (g shellGitRunner) ValidateObjects(ctx context.Context, request objectRepositoryRequest) error {
	info, err := os.Lstat(request.gitDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("pinned repository object directory is unavailable or unsafe")
	}
	remote, err := gitOutput(ctx, request.gitDir, g.binary, "remote", "get-url", "origin")
	if err != nil {
		return fmt.Errorf("pinned repository origin mismatch: %w", err)
	}
	if strings.TrimSpace(remote) != request.repoURL {
		return errors.New("pinned repository origin mismatch")
	}
	resolved, err := gitOutput(ctx, request.gitDir, g.binary, "rev-parse", request.revision+"^{commit}")
	if err != nil {
		return fmt.Errorf("pinned repository commit mismatch: %w", err)
	}
	if strings.TrimSpace(resolved) != request.revision {
		return errors.New("pinned repository commit mismatch")
	}
	return nil
}

func isLowerHexCommit(value string) bool {
	if len(value) != 40 {
		return false
	}
	for _, character := range value {
		if character >= 'a' && character <= 'f' || character >= '0' && character <= '9' {
			continue
		}
		return false
	}
	return true
}
