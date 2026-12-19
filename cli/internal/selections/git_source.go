package selections

import (
	"bytes"
	"context"
	"crypto/sha1" // #nosec G505 -- Git object verification is defined in terms of SHA-1.
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type sourceSuite struct {
	root      string
	objectIDs map[string]string
}

type gitBlobWrite struct {
	repositoryRoot string
	objectID       string
	target         string
	mode           os.FileMode
}

// A pack can be nested in a local checkout. The repository URL in its
// manifest identifies the source only. Read objects from disk, never a remote.
func resolveSourceSuites(ctx context.Context, input MaterializeInput, selection Selection) (map[string]sourceSuite, func(), error) {
	root := input.RepositoryRoot
	if root == "" {
		top, err := gitOutput(ctx, filepath.Dir(selection.ResolvedPath), "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, nil, &MaterializationError{Code: ErrRepositoryMismatch, Path: selection.ResolvedPath, Detail: "place the selection pack inside its local Git checkout", Err: err}
		}
		root = strings.TrimSuffix(top, "\n")
	}
	return exportPinnedRepository(ctx, root, selection)
}

func repositoryURL(repository string) string {
	return "https://github.com/" + repository
}

func exportPinnedRepository(ctx context.Context, root string, selection Selection) (map[string]sourceSuite, func(), error) {
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, &MaterializationError{Code: ErrRepositoryMismatch, Path: root, Detail: "resolve repository root", Err: err}
	}
	if err := validatePinnedRepository(ctx, resolvedRoot, selection.Manifest.Source); err != nil {
		return nil, nil, err
	}
	stage, err := os.MkdirTemp("", "dawn-selection-source-")
	if err != nil {
		return nil, nil, fmt.Errorf("stage pinned selection source: %w", err)
	}
	cleanup := func() { os.RemoveAll(stage) }
	entries, err := listSelectedGitTree(ctx, gitTreeRequest{repositoryRoot: resolvedRoot, revision: strings.ToLower(selection.Manifest.Source.Commit), selection: selection})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	selectedCases := selectedCaseMap(selection)
	objects := make(map[string]string)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			cleanup()
			return nil, nil, err
		}
		if entry.mode == "120000" {
			cleanup()
			return nil, nil, &MaterializationError{Code: ErrUnsafeSourceTree, Path: entry.path, Detail: "symlinks are not supported"}
		}
		if entry.mode != "100644" && entry.mode != "100755" {
			cleanup()
			return nil, nil, &MaterializationError{Code: ErrUnsafeSourceTree, Path: entry.path, Detail: "unsupported Git object mode " + entry.mode}
		}
		target := filepath.Join(stage, filepath.FromSlash(entry.path))
		mode := os.FileMode(0o644)
		if entry.mode == "100755" {
			mode = 0o755
		}
		if err := writeGitBlob(ctx, gitBlobWrite{repositoryRoot: resolvedRoot, objectID: entry.objectID, target: target, mode: mode}); err != nil {
			cleanup()
			return nil, nil, err
		}
		objects[entry.path] = entry.objectID
	}
	suites := make(map[string]sourceSuite)
	for _, suite := range selectedSuiteNames(selection) {
		suiteRoot := filepath.Join(stage, filepath.FromSlash(suite))
		if err := validateSelectedSourceSuite(suiteRoot, suite, selectedCases[suite]); err != nil {
			cleanup()
			return nil, nil, err
		}
		suites[suite] = sourceSuite{root: suiteRoot, objectIDs: objects}
	}
	return suites, cleanup, nil
}

func validatePinnedRepository(ctx context.Context, root string, source Source) error {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return &MaterializationError{Code: ErrRepositoryMismatch, Path: root, Detail: "repository root is not a readable directory", Err: err}
	}
	revision, err := gitOutput(ctx, root, "rev-parse", strings.ToLower(source.Commit)+"^{commit}")
	if err != nil || strings.TrimSpace(revision) != strings.ToLower(source.Commit) {
		return &MaterializationError{Code: ErrRepositoryMismatch, Path: root, Detail: "declared commit is unavailable in repository", Err: err}
	}
	remote, err := gitOutput(ctx, root, "remote", "get-url", "origin")
	if err != nil {
		return &MaterializationError{Code: ErrRepositoryMismatch, Path: root, Detail: "repository origin is unavailable", Err: err}
	}
	if !remoteMatchesRepository(strings.TrimSpace(remote), source.Repository) {
		return &MaterializationError{Code: ErrRepositoryMismatch, Path: root, Detail: fmt.Sprintf("repository origin does not match %q", source.Repository)}
	}
	return nil
}

func writeGitBlob(ctx context.Context, input gitBlobWrite) (err error) {
	sizeText, err := gitOutput(ctx, input.repositoryRoot, "cat-file", "-s", input.objectID)
	if err != nil {
		return &MaterializationError{Code: ErrContentHashMismatch, Path: input.target, Detail: "read Git object size", Err: err}
	}
	size, err := strconv.ParseInt(strings.TrimSpace(sizeText), 10, 64)
	if err != nil || size < 0 {
		return &MaterializationError{Code: ErrContentHashMismatch, Path: input.target, Detail: "invalid Git object size", Err: err}
	}
	if err := os.MkdirAll(filepath.Dir(input.target), 0o755); err != nil {
		return fmt.Errorf("create selected source parent: %w", err)
	}
	file, err := os.OpenFile(input.target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, input.mode)
	if err != nil {
		return fmt.Errorf("create selected source file: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	hasher := sha1.New() // #nosec G401 -- verify bytes against a Git SHA-1 object ID.
	if _, err := fmt.Fprintf(hasher, "blob %d\x00", size); err != nil {
		return fmt.Errorf("hash Git object header: %w", err)
	}
	command := exec.CommandContext(ctx, "git", "cat-file", "blob", input.objectID)
	command.Dir = input.repositoryRoot
	command.Env = gitEnvironment()
	command.Stdout = io.MultiWriter(file, hasher)
	var standardError bytes.Buffer
	command.Stderr = &standardError
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &MaterializationError{Code: ErrContentHashMismatch, Path: input.target, Detail: "read Git object", Err: fmt.Errorf("%w: %s", err, strings.TrimSpace(standardError.String()))}
	}
	if actual := hex.EncodeToString(hasher.Sum(nil)); actual != input.objectID {
		return &MaterializationError{Code: ErrContentHashMismatch, Path: input.target, Detail: "copied bytes do not match Git object " + input.objectID}
	}
	return nil
}

func gitOutput(ctx context.Context, root string, args ...string) (string, error) {
	output, err := gitOutputBytes(ctx, root, args...)
	return string(output), err
}

func gitOutputBytes(ctx context.Context, root string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = root
	command.Env = gitEnvironment()
	output, err := command.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func gitEnvironment() []string {
	return append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=")
}

func remoteMatchesRepository(remote, repository string) bool {
	parsed, err := url.Parse(remote)
	if err != nil || !strings.EqualFold(parsed.Hostname(), "github.com") {
		return false
	}
	remotePath := strings.TrimSuffix(strings.Trim(parsed.Path, "/"), ".git")
	return strings.EqualFold(remotePath, repository)
}
