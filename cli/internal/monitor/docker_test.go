package monitor

import (
	"testing"
)

func TestParseStatsMeasuresCPUAndMemory(t *testing.T) {
	// Given Docker's machine-readable stats with binary memory units.
	raw := []byte(`{"ID":"abc","CPUPerc":"125.50%","MemUsage":"1.5GiB / 8GiB"}`)
	// When
	got, err := parseStats(raw)
	// Then
	if err != nil || len(got) != 1 || got["abc"].CPUPercent != 125.5 || got["abc"].MemoryBytes != 1610612736 {
		t.Fatalf("stats = %#v, error = %v", got, err)
	}
}

func TestParseStatsRejectsUnavailableValues(t *testing.T) {
	for _, raw := range []string{`{"ID":"abc","CPUPerc":"--","MemUsage":"0B / 0B"}`, `{"ID":"abc","CPUPerc":"NaN%","MemUsage":"0B / 0B"}`, `{"ID":"abc","CPUPerc":"0%","MemUsage":"garbage"}`} {
		// When
		_, err := parseStats([]byte(raw))
		// Then
		if err == nil {
			t.Fatalf("accepted unavailable stats %s", raw)
		}
	}
}

func TestTotalsDistinguishUnavailableFromEmptyRun(t *testing.T) {
	// Given
	unavailable := Snapshot{}
	empty := Snapshot{DockerAvailable: true}
	// When
	missing, zero := unavailable.Total(""), empty.Total("")
	// Then
	if missing != nil || zero == nil || zero.CPUPercent != 0 || zero.MemoryBytes != 0 {
		t.Fatalf("unavailable=%+v empty=%+v", missing, zero)
	}
}

func TestTotalsOnlyIncludeSelectedSuite(t *testing.T) {
	// Given
	snapshot := Snapshot{DockerAvailable: true, Containers: []Container{{Suite: "a", Resources: Resources{CPUPercent: 125, MemoryBytes: 1024}}, {Suite: "b", Resources: Resources{CPUPercent: 50, MemoryBytes: 2048}}}}
	// When
	got := snapshot.Total("a")
	// Then
	if got.CPUPercent != 125 || got.MemoryBytes != 1024 {
		t.Fatalf("suite totals = %+v", got)
	}
}
