package agentexecutor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"dawn.local/dawn/runner/runner-core/telemetry"
)

func (e *Executor) startTelemetry(ctx context.Context, runID string, attemptStartedAt time.Time) func() {
	pollCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		previous := telemetry.Snapshot{RunID: runID, Source: "codex_rollout", Status: telemetry.StatusUnavailable}
		for {
			snapshot, err := e.fetchTelemetry(pollCtx, runID)
			if err == nil {
				previous = snapshot
			} else if previous.Status != "" && previous.Status != telemetry.StatusUnavailable {
				previous.Status = telemetry.StatusStale
			}
			if previous.Status != "" {
				previous.AttemptStartedAt = attemptStartedAt
				// Measurements must never change the agent's execution outcome.
				if err := e.persistTelemetry(previous); err != nil {
					return
				}
			}
			if previous.Status == telemetry.StatusFinal {
				return
			}
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (e *Executor) fetchTelemetry(ctx context.Context, runID string) (telemetry.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.baseURL+"/v1/run/telemetry?run_id="+url.QueryEscape(runID), nil)
	if err != nil {
		return telemetry.Snapshot{}, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return telemetry.Snapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return telemetry.Snapshot{}, fmt.Errorf("telemetry status %d", resp.StatusCode)
	}
	var snapshot telemetry.Snapshot
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&snapshot); err != nil {
		return telemetry.Snapshot{}, err
	}
	if snapshot.RunID != runID {
		return telemetry.Snapshot{}, fmt.Errorf("telemetry run changed")
	}
	return snapshot, nil
}

func (e *Executor) persistTelemetry(snapshot telemetry.Snapshot) error {
	return telemetry.Write(e.artifactRoot, snapshot)
}

func (e *Executor) finalTelemetry(ctx context.Context, runID string, attemptStartedAt time.Time) {
	if snapshot, err := e.fetchTelemetry(ctx, runID); err == nil {
		snapshot.AttemptStartedAt = attemptStartedAt
		if err := e.persistTelemetry(snapshot); err != nil {
			return
		}
	}
}
