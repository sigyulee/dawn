package runhistory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

const (
	maxBundleBytes         int64 = 256 << 20
	maxResultsBytes        int64 = 64 << 20
	maxManifestBytes       int64 = 1 << 20
	maxPreparationBytes    int64 = 64 << 10
	maxAttemptRecordBytes  int64 = 1 << 20
	maxRunDirectories            = 4096
	maxInstances                 = 262144
	maxAttemptsPerInstance       = 4096
)

func readJSONFile(path string, limit int64, destination any) error {
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return readError(path, ReadFailureIO, err)
	}
	if pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.Mode().IsRegular() {
		return readError(path, ReadFailureUnsafe, fmt.Errorf("record is not a regular non-symlink file"))
	}
	if pathInfo.Size() > limit {
		return readError(path, ReadFailureTooLarge, fmt.Errorf("record is %d bytes; limit is %d", pathInfo.Size(), limit))
	}
	file, err := os.Open(path)
	if err != nil {
		return readError(path, ReadFailureIO, err)
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil {
		return readError(path, ReadFailureIO, err)
	}
	if !os.SameFile(pathInfo, openedInfo) {
		return readError(path, ReadFailureUnsafe, fmt.Errorf("record changed while opening"))
	}
	decoder := json.NewDecoder(io.LimitReader(file, limit+1))
	if err := decoder.Decode(destination); err != nil {
		return readError(path, ReadFailureInvalid, fmt.Errorf("decode JSON: %w", err))
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return readError(path, ReadFailureInvalid, fmt.Errorf("trailing data: %w", err))
	}
	return nil
}

func readDirectory(path string, limit int) ([]os.DirEntry, error) {
	pathInfo, err := os.Lstat(path)
	if err != nil {
		return nil, readError(path, ReadFailureIO, err)
	}
	if pathInfo.Mode()&os.ModeSymlink != 0 || !pathInfo.IsDir() {
		return nil, readError(path, ReadFailureUnsafe, fmt.Errorf("path is not a non-symlink directory"))
	}
	directory, err := os.Open(path)
	if err != nil {
		return nil, readError(path, ReadFailureIO, err)
	}
	defer directory.Close()
	openedInfo, err := directory.Stat()
	if err != nil {
		return nil, readError(path, ReadFailureIO, err)
	}
	if !os.SameFile(pathInfo, openedInfo) {
		return nil, readError(path, ReadFailureUnsafe, fmt.Errorf("directory changed while opening"))
	}
	entries, err := directory.ReadDir(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, readError(path, ReadFailureIO, err)
	}
	if len(entries) > limit {
		return nil, readError(path, ReadFailureTooLarge, fmt.Errorf("directory has more than %d entries", limit))
	}
	return entries, nil
}
