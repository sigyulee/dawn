package api

import (
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dawn.local/dawn/agent-server/internal/state"
	"dawn.local/dawn/runner/runner-core/telemetry"
)

type liveTelemetry struct {
	mu     sync.Mutex
	runID  string
	reader *telemetry.Reader
}

func (s *Server) handleGetRunTelemetry(w http.ResponseWriter, r *http.Request) {
	s.telemetry.mu.Lock()
	defer s.telemetry.mu.Unlock()
	now := time.Now().UTC()
	current, err := s.store.Read()
	if err != nil {
		http.Error(w, "telemetry state unavailable", http.StatusServiceUnavailable)
		return
	}
	runID := current.Run.RunID
	if requested := r.URL.Query().Get("run_id"); requested != "" && requested != runID {
		http.Error(w, "run changed", http.StatusConflict)
		return
	}
	snapshot := telemetry.Snapshot{RunID: runID, Status: telemetry.StatusUnavailable, Source: "codex_rollout"}
	if runID == "" || runID == "." || runID == ".." || filepath.Base(runID) != runID || strings.ContainsAny(runID, `/\`) || current.Agent.Definition == nil || current.Agent.Definition.Snapshot.Manifest.Name != "codex" {
		writeJSON(w, http.StatusOK, snapshot)
		return
	}
	root := filepath.Join(s.cfg.StateDir, "runs", runID, "home", ".codex", "sessions")
	// A rollout tree must stay inside this server's selected run home.
	if real, err := filepath.EvalSymlinks(root); err == nil {
		stateRoot, rootErr := filepath.EvalSymlinks(s.cfg.StateDir)
		expected := filepath.Join(stateRoot, "runs", runID, "home", ".codex", "sessions")
		if rootErr != nil || real != expected {
			writeJSON(w, http.StatusOK, snapshot)
			return
		}
	}
	if s.telemetry.runID != runID || s.telemetry.reader == nil {
		s.telemetry.runID = runID
		s.telemetry.reader = telemetry.NewReader(root)
	}
	snapshot, err = s.telemetry.reader.Read(r.Context(), now)
	snapshot.RunID = runID
	if snapshot.Status != telemetry.StatusUnavailable {
		switch {
		case err != nil || snapshot.Status == telemetry.StatusStale:
			snapshot.Status = telemetry.StatusStale
		case current.Run.State == state.RunStateExited:
			snapshot.Status = telemetry.StatusFinal
		case now.Sub(snapshot.ObservedAt) > 30*time.Second:
			snapshot.Status = telemetry.StatusStale
		}
	}
	writeJSON(w, http.StatusOK, snapshot)
}
