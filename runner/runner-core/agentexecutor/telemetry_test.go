package agentexecutor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/telemetry"
)

func TestFinalTelemetryPersistsSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/run/telemetry" || r.URL.Query().Get("run_id") != "run-one" {
			t.Errorf("request: %s", r.URL)
		}
		if _, err := w.Write([]byte(`{"run_id":"run-one","status":"final","source":"codex_rollout","tokens":{"input_tokens":10,"cached_input_tokens":4},"context":{}}`)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	e, err := New(Config{BaseURL: server.URL, ArtifactRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	startedAt := time.Unix(100, 0).UTC()
	e.finalTelemetry(context.Background(), "run-one", startedAt)
	payload, err := os.ReadFile(filepath.Join(e.artifactRoot, telemetry.Filename))
	if err != nil {
		t.Fatal(err)
	}
	var got telemetry.Snapshot
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatal(err)
	}
	if got.Tokens.CachedInputTokens == nil || *got.Tokens.CachedInputTokens != 4 {
		t.Fatalf("wrong snapshot: %s", payload)
	}
	if !got.AttemptStartedAt.Equal(startedAt) {
		t.Fatal("attempt identity missing from snapshot")
	}
}

func TestTelemetryCancellationReleasesPoller(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	e, err := New(Config{BaseURL: server.URL, ArtifactRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	stop := e.startTelemetry(context.Background(), "run-one", time.Unix(100, 0))
	<-started
	stop()
}
