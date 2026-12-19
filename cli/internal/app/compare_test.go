package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/cli/internal/runhistory"
)

func Test_runCompare_accepts_format_before_or_after_paths(t *testing.T) {
	// Given: two real on-disk run directories.
	root := t.TempDir()
	baseline := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_base", Name: "baseline"})
	candidate := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_candidate", Name: "candidate"})
	tests := []struct {
		name string
		args []string
	}{
		{name: "format before paths", args: []string{"--format", "json", baseline, candidate}},
		{name: "format after paths", args: []string{baseline, candidate, "--format=json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			application := New(&stdout, &stderr)

			// When: the handler parses the requested ordering.
			err := application.runCompare(context.Background(), tt.args)

			// Then: argument zero remains the baseline in valid JSON.
			if err != nil {
				t.Fatal(err)
			}
			var comparison runhistory.Comparison
			if err := json.Unmarshal(stdout.Bytes(), &comparison); err != nil {
				t.Fatal(err)
			}
			if comparison.BaselineRunID != "run_base" || stderr.Len() != 0 {
				t.Fatalf("unexpected handler output: comparison=%#v stderr=%q", comparison, stderr.String())
			}
		})
	}
}

func Test_runCompare_csv_is_parseable_and_formula_safe(t *testing.T) {
	// Given: a formula-leading baseline label with a comma and newline.
	root := t.TempDir()
	baseline := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_base", Name: "=SUM(1,2)\nraw"})
	candidate := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_candidate", Name: "candidate"})
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr)

	// When: CSV is requested after the positional run paths.
	err := application.runCompare(context.Background(), []string{baseline, candidate, "--format", "csv"})

	// Then: standard CSV readback succeeds and the dangerous label is neutralized as one field.
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(stdout.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 2 || !containsCSVCell(rows, "'=SUM(1,2)\nraw") || stderr.Len() != 0 {
		t.Fatalf("unexpected CSV output: rows=%#v stderr=%q", rows, stderr.String())
	}
}

func Test_runCompare_rejects_unknown_format_and_too_few_paths(t *testing.T) {
	tests := [][]string{{"--format", "yaml", "a", "b"}, {"only-one"}, {"a", "b", "--unknown"}}
	for _, args := range tests {
		var stdout, stderr bytes.Buffer
		application := New(&stdout, &stderr)
		if err := application.runCompare(context.Background(), args); err == nil {
			t.Fatalf("runCompare(%q) unexpectedly succeeded", args)
		}
	}
}

func Test_runCompare_preserves_nonempty_whitespace_only_relative_path(t *testing.T) {
	// Given: an actual relative run directory whose complete name is boundary whitespace.
	root := t.TempDir()
	original := writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_literal", Name: "literal"})
	literal := " \t\n"
	if err := os.Rename(original, filepath.Join(root, literal)); err != nil {
		t.Fatal(err)
	}
	writeAppHistoryFixture(t, root, appHistoryFixture{ID: "run_candidate", Name: "candidate"})
	t.Chdir(root)
	var stdout bytes.Buffer

	// When: the direct command handler compares using the raw relative path bytes.
	err := New(&stdout, &bytes.Buffer{}).runCompare(context.Background(), []string{literal, "run_candidate", "--format=json"})

	// Then: Read receives the path and preserves the literal run as baseline.
	if err != nil {
		t.Fatal(err)
	}
	var comparison runhistory.Comparison
	if err := json.Unmarshal(stdout.Bytes(), &comparison); err != nil {
		t.Fatal(err)
	}
	if comparison.BaselineRunID != "run_literal" || comparison.Runs[0].Path != filepath.Join(root, literal) {
		t.Fatalf("literal path changed: %#v", comparison.Runs)
	}
}

func containsCSVCell(rows [][]string, want string) bool {
	for _, row := range rows {
		for _, cell := range row {
			if cell == want {
				return true
			}
		}
	}
	return false
}
