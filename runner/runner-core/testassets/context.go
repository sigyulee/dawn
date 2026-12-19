package testassets

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"
)

type archiveFile struct {
	source, name string
	mode         fs.FileMode
}

func writePackedFile(ctx context.Context, archive *tar.Writer, entry archiveFile) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.Open(entry.source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("test asset is no longer a regular file")
	}
	header := &tar.Header{Name: entry.name, Mode: int64(entry.mode.Perm()), Size: info.Size(), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0).UTC()}
	if err := archive.WriteHeader(header); err != nil {
		return err
	}
	_, err = io.Copy(archive, contextReader{ctx: ctx, reader: file})
	return err
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

type archiveLimitWriter struct{ buffer *bytes.Buffer }

func (w archiveLimitWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > DefaultMaxArchiveBytes-int64(w.buffer.Len()) {
		return 0, fmt.Errorf("test asset archive exceeds maximum size")
	}
	return w.buffer.Write(p)
}
