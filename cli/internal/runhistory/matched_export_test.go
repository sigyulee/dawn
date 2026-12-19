package runhistory

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func Test_WriteComparisonCSV_preserves_reasoning_value_and_coverage_separate_from_total(t *testing.T) {
	t.Parallel()

	// Given: public attempt totals with separately observed reasoning output.
	reasoning, total := int64(7), int64(11)
	run := Run{ID: "run_reasoning", Attempts: AttemptSummary{
		ReasoningOutputTokens: ObservedTotal{Value: &reasoning, ObservedAttempts: 1, MissingAttempts: 0},
		TotalTokens:           ObservedTotal{Value: &total, ObservedAttempts: 1, MissingAttempts: 0},
	}}
	comparison := Comparison{BaselineRunID: run.ID, Runs: []Run{run}, Differences: []ParameterDifference{}, Pairwise: []PairwiseComparison{}, RepeatGroups: []RepeatGroup{}}

	// When: the public CSV writer emits and the standard library reads it back.
	var output bytes.Buffer
	if err := WriteComparisonCSV(&output, comparison); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(output.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := csvHeaderIndex(t, rows[0])
	reasoningRow := findCSVMetricRow(t, rows[1:], header, "reasoning_output_tokens")
	totalRow := findCSVMetricRow(t, rows[1:], header, "total_tokens")

	// Then: reasoning has its own numeric total/coverage and does not alter total tokens.
	if reasoningRow[header["total"]] != "7" || reasoningRow[header["observed_attempts"]] != "1" || reasoningRow[header["missing_attempts"]] != "0" || totalRow[header["total"]] != "11" {
		t.Fatalf("reasoning row %#v total row %#v", reasoningRow, totalRow)
	}
}

func findCSVMetricRow(t *testing.T, rows [][]string, header map[string]int, name string) []string {
	t.Helper()
	for _, row := range rows {
		if row[header["record_type"]] == "attempt_metric" && row[header["parameter"]] == name {
			return row
		}
	}
	t.Fatalf("attempt metric %q not found", name)
	return nil
}
