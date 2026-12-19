package runhistory

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/platform"
)

func Test_WriteComparisonJSON_is_deterministic_and_preserves_raw_formula_label(t *testing.T) {
	t.Parallel()

	// Given: a comparison whose run label contains spreadsheet syntax, comma, and newline.
	root := t.TempDir()
	base := comparisonFixture("run_base", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded})
	base.Name = "=SUM(1,2)\nraw"
	candidate := comparisonFixture("run_candidate", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateTestFailed})
	comparison, err := Compare(context.Background(), []string{writeFixtureRun(t, root, base), writeFixtureRun(t, root, candidate)})
	if err != nil {
		t.Fatal(err)
	}

	// When: the same typed comparison is encoded twice.
	var first, second bytes.Buffer
	if err := WriteComparisonJSON(&first, comparison); err != nil {
		t.Fatal(err)
	}
	if err := WriteComparisonJSON(&second, comparison); err != nil {
		t.Fatal(err)
	}

	// Then: bytes are stable and JSON retains the exact raw label.
	if first.String() != second.String() {
		t.Fatal("comparison JSON is nondeterministic")
	}
	var decoded Comparison
	if err := json.Unmarshal(first.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Runs[0].Name != "=SUM(1,2)\nraw" {
		t.Fatalf("raw JSON label changed: %q", decoded.Runs[0].Name)
	}
}

func Test_WriteComparisonCSV_escapes_structure_and_neutralizes_formula_cells(t *testing.T) {
	t.Parallel()

	// Given: a comparison with formula-leading, comma-containing, and multiline labels.
	root := t.TempDir()
	base := comparisonFixture("run_base", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateSucceeded})
	base.Name = "=SUM(1,2)\nsecond line"
	base.ExecutionProfile, base.CodexVersion, base.ObservedVersion = "clean", "0.154.0", "0.154.1"
	candidate := comparisonFixture("run_candidate", platform.TargetAuto, []domain.InstanceState{domain.InstanceStateTestFailed})
	candidate.ExecutionProfile, candidate.CodexVersion, candidate.ObservedVersion = "clean", "0.154.0", "0.154.1"
	comparison, err := Compare(context.Background(), []string{writeFixtureRun(t, root, base), writeFixtureRun(t, root, candidate)})
	if err != nil {
		t.Fatal(err)
	}

	// When: CSV is written and parsed back with the standard reader.
	var output bytes.Buffer
	if err := WriteComparisonCSV(&output, comparison); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(output.String())).ReadAll()
	if err != nil {
		t.Fatalf("CSV readback failed: %v\n%s", err, output.String())
	}

	// Then: the run row is one valid record and its label is apostrophe-neutralized without field splitting.
	header := csvHeaderIndex(t, rows[0])
	runRow := findCSVRow(t, rows[1:], csvRowQuery{Column: header["record_type"], Value: "run"})
	if got := runRow[header["run_name"]]; got != "'=SUM(1,2)\nsecond line" {
		t.Fatalf("unsafe or damaged CSV label: %q", got)
	}
	if runRow[header["execution_profile"]] != "clean" || runRow[header["requested_cli_version"]] != "0.154.0" || runRow[header["observed_agent_version"]] != "0.154.1" {
		t.Fatalf("requested/observed protocol metadata missing from CSV: %#v", runRow)
	}
	if len(runRow) != len(rows[0]) {
		t.Fatalf("CSV row width = %d, want %d", len(runRow), len(rows[0]))
	}
	pairRow := findCSVRow(t, rows[1:], csvRowQuery{Column: header["record_type"], Value: "pair"})
	if got := pairRow[header["delta"]]; got != "-1" {
		t.Fatalf("numeric paired delta was changed into text: %q", got)
	}
}

func Test_WriteHistoryJSON_roundtrips_valid_runs_and_factual_errors(t *testing.T) {
	t.Parallel()

	// Given: a typed history containing data and an explicit invalid-record entry.
	history := History{SchemaVersion: ReportSchemaVersion, Root: "/runs", Runs: []Run{{SchemaVersion: ReportSchemaVersion, ID: "run-1", Name: "raw"}}, Errors: []ReadFailure{{Path: "/runs/bad", Kind: ReadFailureInvalid, Message: "truncated"}}}

	// When: history is encoded and decoded.
	var output bytes.Buffer
	if err := WriteHistoryJSON(&output, history); err != nil {
		t.Fatal(err)
	}
	var decoded History
	if err := json.NewDecoder(&output).Decode(&decoded); err != nil && err != io.EOF {
		t.Fatal(err)
	}

	// Then: valid and invalid entries stay distinct.
	if len(decoded.Runs) != 1 || decoded.Runs[0].ID != "run-1" || len(decoded.Errors) != 1 || decoded.Errors[0].Kind != ReadFailureInvalid {
		t.Fatalf("unexpected history roundtrip: %#v", decoded)
	}
}

func csvHeaderIndex(t *testing.T, header []string) map[string]int {
	t.Helper()
	indexes := make(map[string]int, len(header))
	for index, name := range header {
		indexes[name] = index
	}
	for _, required := range []string{"record_type", "run_name"} {
		if _, ok := indexes[required]; !ok {
			t.Fatalf("missing CSV header %q: %#v", required, header)
		}
	}
	return indexes
}

type csvRowQuery struct {
	Column int
	Value  string
}

func findCSVRow(t *testing.T, rows [][]string, query csvRowQuery) []string {
	t.Helper()
	for _, row := range rows {
		if row[query.Column] == query.Value {
			return row
		}
	}
	t.Fatalf("CSV row %q not found", query.Value)
	return nil
}
