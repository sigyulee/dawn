package testassets

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

func TestPackDirHonorsAlreadyCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := PackDirContext(ctx, "does-not-exist")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ignored cancellation: %v", err)
	}
}

type cancelingReader struct {
	cancel context.CancelFunc
	reads  int
}

func (r *cancelingReader) Read(p []byte) (int, error) {
	r.reads++
	if r.reads > 1 {
		return 0, io.EOF
	}
	r.cancel()
	return copy(p, []byte("partial")), nil
}

func TestAssetStreamStopsReadingAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	source := &cancelingReader{cancel: cancel}
	var dst bytes.Buffer
	_, err := io.Copy(&dst, contextReader{ctx: ctx, reader: source})
	if !errors.Is(err, context.Canceled) || source.reads != 1 {
		t.Fatalf("read after cancel: reads=%d err=%v", source.reads, err)
	}
}
