package telemetry

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReaderIncrementalPartialAndTruncatedRollout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	line := `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100,"output_tokens":5}}}}`
	if err := os.WriteFile(path, []byte(line+"\n"+line[:30]), 0600); err != nil {
		t.Fatal(err)
	}
	r := NewReader(dir)
	for range 2 {
		s, err := r.Read(context.Background(), time.Now())
		if err != nil || s.Tokens.InputTokens == nil || *s.Tokens.InputTokens != 100 {
			t.Fatalf("snapshot %+v, %v", s, err)
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line[30:] + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := r.Read(context.Background(), time.Now())
	if err != nil || *s.Tokens.InputTokens != 100 {
		t.Fatalf("duplicate usage: %+v %v", s, err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = r.Read(context.Background(), time.Now())
	if err != nil || s.Tokens.InputTokens != nil {
		t.Fatalf("retained truncated usage: %+v %v", s, err)
	}
}

func TestReader_bounds_large_partial_line_and_resets_on_rotation(t *testing.T) {
	// Given
	directory := t.TempDir()
	path := filepath.Join(directory, "rollout.jsonl")
	valid := []byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100}}}}` + "\n")
	large := append(bytes.Repeat([]byte("x"), readBudget+1024), '\n')
	large = append(large, valid...)
	if err := os.WriteFile(path, large, 0o600); err != nil {
		t.Fatalf("write large rollout: %v", err)
	}
	reader := NewReader(directory)

	// When
	first, firstErr := reader.Read(context.Background(), time.Unix(100, 0).UTC())
	second, secondErr := reader.Read(context.Background(), time.Unix(101, 0).UTC())
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatalf("rotate rollout: %v", err)
	}
	rotated := []byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":7}}}}` + "\n")
	if err := os.WriteFile(path, rotated, 0o600); err != nil {
		t.Fatalf("write rotated rollout: %v", err)
	}
	third, thirdErr := reader.Read(context.Background(), time.Unix(102, 0).UTC())

	// Then
	if firstErr != nil || first.Status != StatusUnavailable {
		t.Fatalf("first bounded read: snapshot=%+v err=%v", first, firstErr)
	}
	if secondErr != nil || second.Tokens.InputTokens == nil || *second.Tokens.InputTokens != 100 {
		t.Fatalf("valid event after large line lost: snapshot=%+v err=%v", second, secondErr)
	}
	if thirdErr != nil || third.Tokens.InputTokens == nil || *third.Tokens.InputTokens != 7 {
		t.Fatalf("rotated telemetry was summed with prior file: snapshot=%+v err=%v", third, thirdErr)
	}
}

func TestReaderDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "other.jsonl")
	if err := os.WriteFile(outside, []byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":999}}}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "other.jsonl")); err != nil {
		t.Fatal(err)
	}
	s, err := NewReader(dir).Read(context.Background(), time.Now())
	if err != nil || s.Status != StatusUnavailable {
		t.Fatalf("followed unrelated session: %+v %v", s, err)
	}
}

func TestReaderPreservesCumulativeUsageAcrossQuotaOnlyEvent(t *testing.T) {
	dir := t.TempDir()
	lines := `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100}}}}` + "\n" + `{"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"primary":{"used_percent":20}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout.jsonl"), []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := NewReader(dir).Read(context.Background(), time.Now())
	if err != nil || s.Tokens.InputTokens == nil || *s.Tokens.InputTokens != 100 || len(s.RateLimits) != 1 {
		t.Fatalf("snapshot: %+v, err=%v", s, err)
	}
}
