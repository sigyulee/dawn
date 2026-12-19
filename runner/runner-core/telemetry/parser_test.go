package telemetry

import (
	"testing"
	"time"
)

func TestParseCumulativeUsageAndQuota(t *testing.T) {
	// Given a cumulative event whose last turn is smaller.
	line := []byte(`{"timestamp":"2024-01-01T01:00:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":900,"cached_input_tokens":600,"output_tokens":50},"last_token_usage":{"input_tokens":90},"model_context_window":200000},"rate_limits":{"primary":{"used_percent":12.5,"window_minutes":300,"resets_at":1800000000},"secondary":null}}}`)
	// When the event is parsed.
	s, ok := ParseEvent(line)
	// Then cumulative usage and last-turn context remain distinct.
	if !ok || s.Tokens.InputTokens == nil || *s.Tokens.InputTokens != 900 || *s.Context.InputTokens != 90 || len(s.RateLimits) != 1 || *s.RateLimits[0].WindowDurationMins != 300 || !s.RateLimits[0].ResetsAt.Equal(time.Unix(1800000000, 0)) {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
}

func TestParseMalformedQuotaPreservesTokens(t *testing.T) {
	for _, quota := range []string{`null`, `{"primary":{"used_percent":"bad"}}`, `{"primary":{"used_percent":"5","window_minutes":"300","resets_at":"2024-01-01T01:00:00Z"}}`} {
		s, ok := ParseEvent([]byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"cached_input_tokens":99}},"rate_limits":` + quota + `}}`))
		if !ok || *s.Tokens.InputTokens != 10 || *s.Tokens.CachedInputTokens != 10 {
			t.Fatalf("quota %s damaged tokens: %+v", quota, s)
		}
	}
}

func TestParseIgnoresNonUsageAndMalformedEvents(t *testing.T) {
	for _, line := range []string{`{`, `{"type":"response_item"}`, `{"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":null}}`} {
		if _, ok := ParseEvent([]byte(line)); ok {
			t.Fatalf("accepted %s", line)
		}
	}
}

func TestParseStringQuotaWindowAndReset(t *testing.T) {
	s, ok := ParseEvent([]byte(`{"type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"secondary":{"used_percent":"7.5","window_duration_mins":"10080","resets_at":"2024-01-01T01:00:00Z"}}}}`))
	if !ok || s.Tokens.InputTokens != nil || len(s.RateLimits) != 1 {
		t.Fatalf("snapshot: %+v", s)
	}
	w := s.RateLimits[0]
	if w.UsedPercent == nil || *w.UsedPercent != 7.5 || w.WindowDurationMins == nil || *w.WindowDurationMins != 10080 || w.ResetsAt == nil || w.ResetsAt.Format(time.RFC3339) != "2024-01-01T01:00:00Z" {
		t.Fatalf("window: %+v", w)
	}
}
