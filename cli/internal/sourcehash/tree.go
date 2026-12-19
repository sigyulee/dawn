package sourcehash

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

type treeEntry struct {
	path string
	mode fs.FileMode
}

// Tree returns a path-, mode-, and byte-sensitive digest without following
// symlinks. Git administrative data is not source content and is excluded.
func Tree(ctx context.Context, root string) (string, error) {
	entries := make([]treeEntry, 0)
	err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.Name() == ".git" && entry.IsDir() {
			return filepath.SkipDir
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported source file %s", current)
		}
		relative, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		entries = append(entries, treeEntry{path: filepath.ToSlash(relative), mode: info.Mode().Perm()})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })
	hasher := sha256.New()
	var number [8]byte
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		writeUint64(hasher, number[:], uint64(len(entry.path)))
		hasher.Write([]byte(entry.path))
		writeUint64(hasher, number[:], uint64(entry.mode))
		file, err := os.Open(filepath.Join(root, filepath.FromSlash(entry.path)))
		if err != nil {
			return "", err
		}
		info, err := file.Stat()
		if err != nil {
			return "", errors.Join(err, file.Close())
		}
		writeUint64(hasher, number[:], uint64(info.Size()))
		if err := copyFileBytes(ctx, hasher, file); err != nil {
			return "", errors.Join(err, file.Close())
		}
		if err := file.Close(); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func writeUint64(writer hash.Hash, buffer []byte, value uint64) {
	binary.BigEndian.PutUint64(buffer, value)
	writer.Write(buffer)
}

func copyFileBytes(ctx context.Context, destination io.Writer, source io.Reader) error {
	buffer := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		count, err := source.Read(buffer)
		if count > 0 {
			if _, writeErr := destination.Write(buffer[:count]); writeErr != nil {
				return writeErr
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
