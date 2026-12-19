package localexecutor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"dawn.local/dawn/runner/runner-core/platform"
)

func imageArchivePath(dir, reference string) string {
	digest := sha256.Sum256([]byte(reference))
	return filepath.Join(dir, hex.EncodeToString(digest[:])+".tar")
}

func imageArchivePathForPlatform(dir, reference string, imagePlatform platform.Platform) string {
	digest := sha256.Sum256([]byte(reference + "\x00platform=" + string(imagePlatform)))
	return filepath.Join(dir, hex.EncodeToString(digest[:])+".tar")
}

func (p imagePreparer) loadArchive(ctx context.Context, caseID, reference string) (bool, error) {
	if p.cfg.ArchiveDir == "" {
		return false, nil
	}
	path := imageArchivePathForPlatform(p.cfg.ArchiveDir, reference, p.policy.Effective)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect image archive: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false, fmt.Errorf("image archive %q is not a nonempty regular file", path)
	}
	p.emit(ImageProgress{Stage: "load", CaseID: caseID, Message: "Loading cached " + reference})
	if _, err := p.docker.runDocker(ctx, "load", "--input", path); err != nil {
		return false, fmt.Errorf("load image archive %q: %w", path, err)
	}
	exists, err := p.imageExists(ctx, reference)
	if err != nil {
		return false, fmt.Errorf("verify loaded image %q: %w", reference, err)
	}
	if !exists {
		return false, fmt.Errorf("image archive %q did not contain expected image %q", path, reference)
	}
	return true, nil
}

func (p imagePreparer) saveArchive(ctx context.Context, caseID, reference string) error {
	if p.cfg.ArchiveDir == "" {
		return nil
	}
	path := imageArchivePathForPlatform(p.cfg.ArchiveDir, reference, p.policy.Effective)
	if info, err := os.Stat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("image archive %q is not a nonempty regular file", path)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect image archive: %w", err)
	}
	file, err := os.CreateTemp(p.cfg.ScratchRoot, "dawn-image-*.tar")
	if err != nil {
		return fmt.Errorf("create temporary image archive: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temporary archive: %w", err)
	}
	p.emit(ImageProgress{Stage: "save", CaseID: caseID, Message: "Caching " + reference})
	exportRef, err := p.archiveExportReference(ctx, reference)
	if err != nil {
		return err
	}
	if _, err := p.docker.runDocker(ctx, "save", "--output", tempPath, exportRef); err != nil {
		return fmt.Errorf("save image archive for %q: %w", reference, err)
	}
	info, err := os.Stat(tempPath)
	if err != nil {
		return fmt.Errorf("inspect saved image archive: %w", err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("Docker saved an empty image archive for %q", reference)
	}
	if err := publishImageArchive(ctx, tempPath, path); err != nil {
		return fmt.Errorf("publish image archive: %w", err)
	}
	return nil
}

func publishImageArchive(ctx context.Context, source, target string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(source, target); err == nil {
		return nil
	} else if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	// Scratch and archive storage may be on different volumes. Copy to a sibling
	// temporary file before the final atomic rename, never expose a partial tar.
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.CreateTemp(filepath.Dir(target), ".dawn-image-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	_, copyErr := io.Copy(output, archiveContextReader{ctx: ctx, reader: input})
	if copyErr == nil {
		copyErr = output.Sync()
	}
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(output.Name(), target)
}

type archiveContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r archiveContextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}
