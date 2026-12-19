package telemetry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const readBudget = 4 << 20
const lineLimit = 1 << 20

type fileCursor struct {
	info     fs.FileInfo
	offset   int64
	pending  []byte
	discard  bool
	snapshot Snapshot
}

// Reader is owned by one caller; each poll reads at most four MiB of new data.
type Reader struct {
	root  string
	files map[string]*fileCursor
}

func NewReader(sessionRoot string) *Reader {
	return &Reader{root: sessionRoot, files: make(map[string]*fileCursor)}
}

func (r *Reader) Read(ctx context.Context, now time.Time) (Snapshot, error) {
	remaining, entries := readBudget, 0
	exhausted := false
	err := filepath.WalkDir(r.root, func(path string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(walkErr, os.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		entries++
		if entries > 2048 || remaining <= 0 {
			exhausted = true
			return fs.SkipAll
		}
		if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		if len(r.files) >= 256 && r.files[path] == nil {
			return nil
		}
		consumed, err := r.readFile(path, remaining, now)
		remaining -= consumed
		return err
	})
	s := Snapshot{Source: "codex_rollout", Status: StatusUnavailable}
	for _, cursor := range r.files {
		if cursor.offset < cursor.info.Size() {
			exhausted = true
		}
		v := cursor.snapshot
		addTokens(&s.Tokens, v.Tokens)
		if v.ObservedAt.After(s.ObservedAt) {
			s.ObservedAt = v.ObservedAt
			s.Context = v.Context
		}
	}
	var quotaAt time.Time
	for _, cursor := range r.files {
		if len(cursor.snapshot.RateLimits) > 0 && !cursor.snapshot.ObservedAt.Before(quotaAt) {
			s.RateLimits = cursor.snapshot.RateLimits
			quotaAt = cursor.snapshot.ObservedAt
		}
	}
	if hasTokens(s.Tokens) || len(s.RateLimits) > 0 {
		s.Status = StatusLive
		if exhausted {
			s.Status = StatusStale
		}
	}
	return s, err
}

func (r *Reader) readFile(path string, budget int, now time.Time) (int, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !os.SameFile(info, opened) {
		return 0, nil
	}
	cursor := r.files[path]
	if cursor == nil || !os.SameFile(cursor.info, opened) || opened.Size() < cursor.offset || (opened.Size() == cursor.offset && !opened.ModTime().Equal(cursor.info.ModTime())) {
		cursor = &fileCursor{info: opened}
		r.files[path] = cursor
	}
	cursor.info = opened
	if _, err := f.Seek(cursor.offset, io.SeekStart); err != nil {
		return 0, err
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(budget)))
	if err != nil {
		return 0, err
	}
	cursor.offset += int64(len(data))
	consumed := len(data)
	for len(data) > 0 {
		end := bytes.IndexByte(data, '\n')
		if end < 0 {
			if !cursor.discard && len(cursor.pending)+len(data) <= lineLimit {
				cursor.pending = append(cursor.pending, data...)
			} else {
				cursor.pending = nil
				cursor.discard = true
			}
			break
		}
		if !cursor.discard && len(cursor.pending)+end <= lineLimit {
			line := append(cursor.pending, data[:end]...)
			if snapshot, ok := ParseEvent(line); ok {
				if snapshot.ObservedAt.IsZero() {
					snapshot.ObservedAt = now
				}
				if !hasTokens(snapshot.Tokens) {
					snapshot.Tokens = cursor.snapshot.Tokens
					snapshot.Context = cursor.snapshot.Context
				}
				// Missing or null quota is unavailable, rather than zero usage.
				cursor.snapshot = snapshot
			}
		}
		cursor.pending = nil
		cursor.discard = false
		data = data[end+1:]
	}
	return consumed, nil
}

func addTokens(dst *TokenUsage, src TokenUsage) {
	pairs := [][2]**int64{{&dst.InputTokens, &src.InputTokens}, {&dst.OutputTokens, &src.OutputTokens}, {&dst.CachedInputTokens, &src.CachedInputTokens}, {&dst.ReasoningOutputTokens, &src.ReasoningOutputTokens}, {&dst.TotalTokens, &src.TotalTokens}}
	for _, pair := range pairs {
		if *pair[1] == nil {
			continue
		}
		value := **pair[1]
		if *pair[0] != nil {
			value += **pair[0]
		}
		*pair[0] = &value
	}
}
