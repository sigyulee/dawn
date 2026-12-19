package selections

import (
	"context"
	"crypto/sha1" // #nosec G505 -- selection evidence stores Git blob SHA-1 identifiers.
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

type copySuiteInput struct {
	source      string
	destination string
	caseIDs     []string
}

type copyFileInput struct {
	source      string
	destination string
	mode        fs.FileMode
}

func validateEvidenceFiles(ctx context.Context, selection Selection, suites map[string]sourceSuite) error {
	for _, task := range selection.Tasks {
		source := suites[task.Suite]
		for _, evidence := range task.EvidenceFiles {
			if err := ctx.Err(); err != nil {
				return err
			}
			relative := strings.TrimPrefix(evidence.Path, task.Suite+"/")
			actual, ok := source.objectIDs[evidence.Path]
			if !ok {
				path := filepath.Join(source.root, filepath.FromSlash(relative))
				var err error
				actual, err = gitBlobHashFile(ctx, path)
				if err != nil {
					return &MaterializationError{Code: ErrEvidenceHashMismatch, Suite: task.Suite, CaseID: task.ID, Path: evidence.Path, Detail: "read evidence file", Err: err}
				}
			}
			if !strings.EqualFold(actual, evidence.GitBlobSHA1) {
				return &MaterializationError{Code: ErrEvidenceHashMismatch, Suite: task.Suite, CaseID: task.ID, Path: evidence.Path, Detail: fmt.Sprintf("Git blob hash %s does not match declared %s", actual, evidence.GitBlobSHA1)}
			}
		}
	}
	return nil
}

func copySelectedSuite(ctx context.Context, input copySuiteInput) error {
	selected := make(map[string]struct{}, len(input.caseIDs))
	for _, caseID := range input.caseIDs {
		selected[caseID] = struct{}{}
	}
	if err := os.MkdirAll(input.destination, 0o755); err != nil {
		return fmt.Errorf("create materialized suite: %w", err)
	}
	err := filepath.WalkDir(input.source, func(current string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(input.source, current)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		relative = filepath.ToSlash(relative)
		include, skipDirectory := includeSuiteRelative(relative, entry.IsDir(), selected)
		if skipDirectory {
			return filepath.SkipDir
		}
		if !include {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return &MaterializationError{Code: ErrUnsafeSourceTree, Path: relative, Detail: "symlinks are not supported"}
		}
		target := filepath.Join(input.destination, filepath.FromSlash(relative))
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return &MaterializationError{Code: ErrUnsafeSourceTree, Path: relative, Detail: "unsupported non-regular source file"}
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyRegularFile(ctx, copyFileInput{source: current, destination: target, mode: info.Mode().Perm()})
	})
	if err != nil {
		return err
	}
	return rewriteSuiteCases(filepath.Join(input.destination, "suite.toml"), input.caseIDs)
}

func includeSuiteRelative(relative string, directory bool, selected map[string]struct{}) (bool, bool) {
	parts := strings.Split(relative, "/")
	if parts[0] != "cases" {
		return true, false
	}
	if len(parts) == 1 {
		return true, false
	}
	_, include := selected[parts[1]]
	return include, directory && len(parts) == 2 && !include
}

func copyRegularFile(ctx context.Context, request copyFileInput) (err error) {
	input, err := os.Open(request.source)
	if err != nil {
		return fmt.Errorf("open source file: %w", err)
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	if err := os.MkdirAll(filepath.Dir(request.destination), 0o755); err != nil {
		return fmt.Errorf("create destination parent: %w", err)
	}
	output, err := os.OpenFile(request.destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, request.mode)
	if err != nil {
		return fmt.Errorf("create destination file: %w", err)
	}
	defer func() { err = errors.Join(err, output.Close()) }()
	_, err = io.Copy(output, contextSourceReader{ctx: ctx, reader: input})
	if err != nil {
		return fmt.Errorf("copy source file: %w", err)
	}
	return nil
}

type contextSourceReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextSourceReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func rewriteSuiteCases(path string, caseIDs []string) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read materialized suite metadata: %w", err)
	}
	var document map[string]any
	if err := toml.Unmarshal(body, &document); err != nil {
		return fmt.Errorf("decode materialized suite metadata: %w", err)
	}
	document["cases"] = append([]string(nil), caseIDs...)
	body, err = toml.Marshal(document)
	if err != nil {
		return fmt.Errorf("encode materialized suite metadata: %w", err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return fmt.Errorf("write materialized suite metadata: %w", err)
	}
	return nil
}

func gitBlobHashFile(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("evidence is not a regular file")
	}
	hasher := sha1.New() // #nosec G401 -- compare with a declared Git blob identifier.
	if _, err := fmt.Fprintf(hasher, "blob %d\x00", info.Size()); err != nil {
		return "", err
	}
	if _, err := io.Copy(hasher, contextSourceReader{ctx: ctx, reader: file}); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
