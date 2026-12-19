package runhistory

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func Test_exports_neutralize_terminal_controls_only_on_human_display_surfaces(t *testing.T) {
	t.Parallel()

	// Given: an untrusted name containing a complete OSC control sequence and a formula prefix.
	rawName := "=label\x1b]8;;https://example.invalid\x07click\x1b]8;;\x07"
	run := Run{SchemaVersion: ReportSchemaVersion, ID: "run_control", Path: "/tmp/control", Name: rawName, CreatedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Requested: RequestedConfiguration{ExecutionProfile: "ordinary"}}
	history := History{SchemaVersion: ReportSchemaVersion, Root: "/tmp", Runs: []Run{run}, Errors: []ReadFailure{}}
	comparison := Comparison{SchemaVersion: ReportSchemaVersion, BaselineRunID: run.ID, Runs: []Run{run}, Differences: []ParameterDifference{}, Pairwise: []PairwiseComparison{}, RepeatGroups: []RepeatGroup{}}

	// When: raw JSON, human text, and spreadsheet CSV are emitted.
	var jsonOutput, textOutput, csvOutput bytes.Buffer
	if err := WriteHistoryJSON(&jsonOutput, history); err != nil {
		t.Fatal(err)
	}
	if err := WriteHistoryText(&textOutput, history); err != nil {
		t.Fatal(err)
	}
	if err := WriteComparisonCSV(&csvOutput, comparison); err != nil {
		t.Fatal(err)
	}

	// Then: JSON round-trips the raw value, while terminal-facing bytes contain no ESC/BEL.
	var decoded History
	if err := json.Unmarshal(jsonOutput.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Runs[0].Name != rawName {
		t.Fatalf("raw JSON name changed: %q", decoded.Runs[0].Name)
	}
	for surface, body := range map[string][]byte{"text": textOutput.Bytes(), "csv": csvOutput.Bytes()} {
		if bytes.ContainsRune(body, '\x1b') || bytes.ContainsRune(body, '\x07') {
			t.Fatalf("%s retained executable terminal controls: %q", surface, body)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(csvOutput.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := csvHeaderIndex(t, rows[0])
	runRow := findCSVRow(t, rows[1:], csvRowQuery{Column: header["record_type"], Value: "run"})
	if got := runRow[header["run_name"]]; got != "'=label\\x1b]8;;https://example.invalid\\x07click\\x1b]8;;\\x07" {
		t.Fatalf("unexpected display-safe CSV value: %q", got)
	}
}
