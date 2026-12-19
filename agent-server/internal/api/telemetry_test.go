package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"dawn.local/dawn/agent-server/internal/config"
	"dawn.local/dawn/agent-server/internal/state"
	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/telemetry"
)

func TestTelemetryEndpointScopesSelectedRun(t *testing.T) {
	dir := t.TempDir()
	store := state.NewStore(filepath.Join(dir, "state.json"))
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(s *state.ServerState) error {
		s.Agent.Definition = &state.DefinitionRecord{Snapshot: agentdef.DefinitionSnapshot{Manifest: agentdef.Manifest{Name: "codex"}}}
		s.Run = state.RunRecord{RunID: "selected", State: state.RunStateRunning}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, runID := range []string{"selected", "unrelated"} {
		root := filepath.Join(dir, "runs", runID, "home", ".codex", "sessions")
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "rollout.jsonl"), []byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":17}}}}`+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	server := NewServer(config.Config{StateDir: dir}, store, nil, nil)
	w := httptest.NewRecorder()
	server.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/run/telemetry?run_id=selected", nil))
	var got telemetry.Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || got.RunID != "selected" || got.Tokens.InputTokens == nil || *got.Tokens.InputTokens != 17 {
		t.Fatalf("unexpected telemetry: %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	server.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/run/telemetry?run_id=unrelated", nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("wrong run accepted: %d", w.Code)
	}
}
