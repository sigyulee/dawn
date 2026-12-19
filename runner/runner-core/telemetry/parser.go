package telemetry

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// ParseEvent extracts only measurements, never rollout prompts, responses or credentials.
func ParseEvent(line []byte) (Snapshot, bool) {
	var event struct {
		Timestamp time.Time `json:"timestamp"`
		Type      string    `json:"type"`
		Payload   struct {
			Type       string          `json:"type"`
			Info       json.RawMessage `json:"info"`
			RateLimits json.RawMessage `json:"rate_limits"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &event) != nil || event.Type != "event_msg" || event.Payload.Type != "token_count" {
		return Snapshot{}, false
	}
	s := Snapshot{ObservedAt: event.Timestamp, Source: "codex_rollout", Status: StatusLive}
	var info struct {
		Total  TokenUsage `json:"total_token_usage"`
		Last   TokenUsage `json:"last_token_usage"`
		Window *int64     `json:"model_context_window"`
	}
	if json.Unmarshal(event.Payload.Info, &info) == nil {
		s.Tokens = sanitizeTokens(info.Total)
		s.Context = ContextUsage{InputTokens: nonnegative(info.Last.InputTokens), WindowTokens: nonnegative(info.Window)}
	}
	s.RateLimits = parseRateLimits(event.Payload.RateLimits)
	return s, hasTokens(s.Tokens) || len(s.RateLimits) > 0
}

func nonnegative(value *int64) *int64 {
	if value != nil && *value < 0 {
		return nil
	}
	return value
}

func sanitizeTokens(tokens TokenUsage) TokenUsage {
	tokens.InputTokens = nonnegative(tokens.InputTokens)
	tokens.OutputTokens = nonnegative(tokens.OutputTokens)
	tokens.CachedInputTokens = nonnegative(tokens.CachedInputTokens)
	tokens.ReasoningOutputTokens = nonnegative(tokens.ReasoningOutputTokens)
	tokens.TotalTokens = nonnegative(tokens.TotalTokens)
	if tokens.InputTokens != nil && tokens.CachedInputTokens != nil && *tokens.CachedInputTokens > *tokens.InputTokens {
		v := *tokens.InputTokens
		tokens.CachedInputTokens = &v
	}
	return tokens
}

func hasTokens(t TokenUsage) bool {
	return t.InputTokens != nil || t.OutputTokens != nil || t.TotalTokens != nil || t.CachedInputTokens != nil || t.ReasoningOutputTokens != nil
}

func parseRateLimits(raw json.RawMessage) []RateLimitWindow {
	var windows map[string]json.RawMessage
	if json.Unmarshal(raw, &windows) != nil {
		return nil
	}
	var out []RateLimitWindow
	for _, name := range []string{"primary", "secondary"} {
		var fields map[string]json.RawMessage
		if json.Unmarshal(windows[name], &fields) != nil || fields == nil {
			continue
		}
		w := RateLimitWindow{Name: name, UsedPercent: numeric(fields["used_percent"])}
		if w.UsedPercent != nil && (*w.UsedPercent < 0 || *w.UsedPercent > 100) {
			w.UsedPercent = nil
		}
		minutes := numeric(fields["window_minutes"])
		if minutes == nil {
			minutes = numeric(fields["window_duration_mins"])
		}
		if minutes != nil && *minutes > 0 && *minutes < math.MaxInt64 && math.Trunc(*minutes) == *minutes {
			value := int64(*minutes)
			w.WindowDurationMins = &value
		}
		w.ResetsAt = resetTime(fields["resets_at"])
		if w.UsedPercent != nil || w.WindowDurationMins != nil || w.ResetsAt != nil {
			out = append(out, w)
		}
	}
	return out
}

func numeric(raw json.RawMessage) *float64 {
	value, err := strconv.ParseFloat(strings.Trim(string(raw), `"`), 64)
	if err != nil || math.IsInf(value, 0) || math.IsNaN(value) {
		return nil
	}
	return &value
}

func resetTime(raw json.RawMessage) *time.Time {
	if value := numeric(raw); value != nil && *value > 0 && *value < 253402300800 {
		t := time.Unix(int64(*value), 0).UTC()
		return &t
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		if t, err := time.Parse(time.RFC3339, value); err == nil {
			return &t
		}
	}
	return nil
}
