package selections

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

const (
	maxArchiveBytes   = int64(64 << 20)
	maxArchiveEntries = 512
	manifestEntry     = "benchmark_selection/selection.json"
)

func readZipManifest(rawPath, sourcePath string) ([]byte, error) {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return nil, pathValidationError(ErrInvalidSource, rawPath, sourcePath, fmt.Sprintf("stat ZIP: %v", err))
	}
	if !info.Mode().IsRegular() {
		return nil, pathValidationError(ErrInvalidSource, rawPath, sourcePath, "ZIP source is not a regular file")
	}
	if info.Size() > maxArchiveBytes {
		return nil, pathValidationError(ErrArchiveTooLarge, rawPath, sourcePath, "ZIP exceeds size limit")
	}
	archive, err := zip.OpenReader(sourcePath)
	if err != nil {
		return nil, pathValidationError(ErrInvalidSource, rawPath, sourcePath, fmt.Sprintf("open ZIP: %v", err))
	}
	defer func() { _ = archive.Close() }()
	if len(archive.File) > maxArchiveEntries {
		return nil, pathValidationError(ErrArchiveEntryLimit, rawPath, sourcePath, "ZIP contains too many entries")
	}
	var manifest *zip.File
	for _, entry := range archive.File {
		if !safeArchivePath(entry.Name) {
			return nil, pathValidationError(ErrUnsafePath, rawPath, sourcePath, fmt.Sprintf("unsafe ZIP entry %q", entry.Name))
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return nil, pathValidationError(ErrSymlinkEntry, rawPath, sourcePath, fmt.Sprintf("symlink ZIP entry %q is not allowed", entry.Name))
		}
		if entry.Name != manifestEntry {
			continue
		}
		if manifest != nil {
			return nil, pathValidationError(ErrDuplicateSet, rawPath, sourcePath, "selection manifest appears more than once")
		}
		manifest = entry
	}
	if manifest == nil {
		return nil, pathValidationError(ErrMissingManifest, rawPath, sourcePath, "ZIP must contain benchmark_selection/selection.json")
	}
	if manifest.UncompressedSize64 > uint64(maxManifestBytes) {
		return nil, pathValidationError(ErrManifestTooLarge, rawPath, sourcePath, "selection manifest exceeds size limit")
	}
	reader, err := manifest.Open()
	if err != nil {
		return nil, pathValidationError(ErrInvalidSource, rawPath, sourcePath, fmt.Sprintf("open manifest entry: %v", err))
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(io.LimitReader(reader, maxManifestBytes+1))
	if err != nil {
		return nil, pathValidationError(ErrInvalidSource, rawPath, sourcePath, fmt.Sprintf("read manifest entry: %v", err))
	}
	if int64(len(data)) > maxManifestBytes {
		return nil, pathValidationError(ErrManifestTooLarge, rawPath, sourcePath, "selection manifest exceeds size limit")
	}
	return data, nil
}

func safeArchivePath(name string) bool {
	if name == "" || strings.ContainsRune(name, '\x00') || strings.ContainsRune(name, '\\') || path.IsAbs(name) {
		return false
	}
	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" {
		return false
	}
	clean := path.Clean(trimmed)
	if clean != trimmed || clean == "." {
		return false
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".." || part == "." {
			return false
		}
	}
	return true
}
