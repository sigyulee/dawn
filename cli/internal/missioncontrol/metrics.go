package missioncontrol

import (
	"fmt"
	"strings"
	"time"

	"dawn.local/dawn/cli/internal/monitor"
	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-core/telemetry"
)

type tokenTotals struct {
	Input, Output, Cached                       int64
	CacheInput, CacheMatched                    int64
	CachePairs                                  int
	InputKnown, OutputKnown, CachedKnown, Count int
	Latest                                      telemetry.Snapshot
	AllFinal                                    bool
	Stale                                       bool
}

func aggregateTokens(instances []runnerapi.InstanceSnapshot, live map[string]telemetry.Snapshot, now time.Time) tokenTotals {
	out := tokenTotals{Count: len(instances), AllFinal: len(instances) > 0}
	for _, instance := range instances {
		startedAt := latestAttemptStartedAt(instance)
		measurement := telemetryForAttempt(live[instance.Instance.InstanceID], startedAt)
		input, output, cached := measurement.Tokens.InputTokens, measurement.Tokens.OutputTokens, measurement.Tokens.CachedInputTokens
		final := measurement.Status == telemetry.StatusFinal
		result := instance.Result
		if result != nil && !startedAt.IsZero() && !result.CreatedAt.IsZero() && result.CreatedAt.Before(startedAt) {
			result = nil
		}
		if result != nil && result.Usage != nil {
			input = result.Usage.InputTokens
			output = result.Usage.OutputTokens
			cached = result.Usage.CachedInputTokens
			final = true
		}
		out.AllFinal = out.AllFinal && final
		if !final && !measurement.ObservedAt.IsZero() && (now.Sub(measurement.ObservedAt) > 10*time.Second || measurement.Status == telemetry.StatusStale || measurement.Status == telemetry.StatusUnavailable) {
			out.Stale = true
		}
		if input != nil {
			out.Input += *input
			out.InputKnown++
		}
		if output != nil {
			out.Output += *output
			out.OutputKnown++
		}
		if cached != nil {
			out.Cached += *cached
			out.CachedKnown++
		}
		if input != nil && cached != nil && *input >= *cached && *cached >= 0 {
			out.CacheInput += *input
			out.CacheMatched += *cached
			out.CachePairs++
		}
		if measurement.ObservedAt.After(out.Latest.ObservedAt) {
			out.Latest = measurement
		}
	}
	return out
}

func cacheRatio(input, cached *int64) string {
	if input == nil || cached == nil || *input <= 0 || *cached < 0 || *cached > *input {
		return "N/A"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(*cached)/float64(*input))
}

func telemetryAge(snapshot telemetry.Snapshot, now time.Time) string {
	if snapshot.Status == telemetry.StatusFinal {
		return "final"
	}
	if snapshot.ObservedAt.IsZero() {
		return "N/A"
	}
	age := now.Sub(snapshot.ObservedAt)
	if snapshot.Status == telemetry.StatusStale || snapshot.Status == telemetry.StatusUnavailable || age > 10*time.Second {
		return "stale · " + snapshot.ObservedAt.Local().Format("15:04:05")
	}
	return "live · " + snapshot.ObservedAt.Local().Format("15:04:05")
}

func tokenCount(value int64, known, total int) string {
	if known == 0 {
		return "N/A"
	}
	text := fmt.Sprintf("%d", value)
	if known < total {
		text += "+"
	}
	return text
}

func (m *model) renderTokenLine() string {
	totals := aggregateTokens(m.allInstances, m.telemetry, m.currentTime())
	ratio := "N/A"
	if totals.CachePairs > 0 {
		ratio = cacheRatio(&totals.CacheInput, &totals.CacheMatched)
	}
	status := telemetryAge(totals.Latest, m.currentTime())
	if totals.AllFinal {
		status = "final"
	} else if totals.Stale {
		status = "stale · " + totals.Latest.ObservedAt.Local().Format("15:04:05")
	}
	if totals.InputKnown+totals.OutputKnown+totals.CachedKnown > 0 && (totals.InputKnown < totals.Count || totals.OutputKnown < totals.Count || totals.CachedKnown < totals.Count) {
		status = "partial · " + status
	}
	return fmt.Sprintf("Tokens (latest attempts)  in %s  out %s  cached %s  cache %s  · %s", tokenCount(totals.Input, totals.InputKnown, totals.Count), tokenCount(totals.Output, totals.OutputKnown, totals.Count), tokenCount(totals.Cached, totals.CachedKnown, totals.Count), ratio, status)
}

func (m *model) renderQuotaLine() string {
	var latest telemetry.Snapshot
	for _, instance := range m.allInstances {
		snapshot := telemetryForAttempt(m.telemetry[instance.Instance.InstanceID], latestAttemptStartedAt(instance))
		if len(snapshot.RateLimits) > 0 && snapshot.ObservedAt.After(latest.ObservedAt) {
			latest = snapshot
		}
	}
	parts := []string{"Quota"}
	for _, window := range latest.RateLimits {
		if window.UsedPercent == nil || window.ResetsAt == nil || window.WindowDurationMins == nil {
			continue
		}
		label := fmt.Sprintf("%dm", *window.WindowDurationMins)
		switch *window.WindowDurationMins {
		case 300:
			label = "5h"
		case 10080:
			label = "weekly"
		}
		parts = append(parts, fmt.Sprintf("%s %.0f%% used · reset %s", label, *window.UsedPercent, window.ResetsAt.Local().Format("Jan 02 15:04")))
	}
	if len(parts) == 1 {
		return "Quota  N/A"
	}
	parts = append(parts, telemetryAge(latest, m.currentTime()))
	return strings.Join(parts, "  ")
}

func resourceText(resource *monitor.Resources) string {
	if resource == nil {
		return "N/A"
	}
	memory := fmt.Sprintf("%.1f MiB", float64(resource.MemoryBytes)/(1<<20))
	if resource.MemoryBytes >= 1<<30 {
		memory = fmt.Sprintf("%.1f GiB", float64(resource.MemoryBytes)/(1<<30))
	}
	return fmt.Sprintf("%.2f cores / %s", resource.CPUPercent/100, memory)
}

func (m *model) renderResourcesLine() string {
	status := "N/A"
	if !m.resources.ObservedAt.IsZero() {
		status = "updated " + m.resources.ObservedAt.Local().Format("15:04:05")
		if m.currentTime().Sub(m.resources.ObservedAt) > 10*time.Second {
			status = "stale"
		}
	}
	host := "N/A"
	if resource := m.resources.Host; resource != nil {
		host = fmt.Sprintf("%.0f%% / %.1f of %.1f GiB", resource.CPUPercent, float64(resource.MemoryBytes)/(1<<30), float64(resource.MemoryLimitBytes)/(1<<30))
	}
	line := "CPU / RAM  host " + host + "  run " + resourceText(m.resources.Total(""))
	if m.selectedSuite != "" {
		line += "  suite " + resourceText(m.resources.Total(m.selectedSuite))
	}
	return line + "  · " + status
}
