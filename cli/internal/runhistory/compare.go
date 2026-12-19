package runhistory

import (
	"context"
	"fmt"
)

func Compare(ctx context.Context, runPaths []string) (Comparison, error) {
	if len(runPaths) < 2 {
		return Comparison{}, fmt.Errorf("compare requires at least two run paths")
	}
	runs := make([]Run, 0, len(runPaths))
	seenRunIDs := make(map[string]string, len(runPaths))
	for _, path := range runPaths {
		if err := ctx.Err(); err != nil {
			return Comparison{}, err
		}
		run, err := Read(ctx, path)
		if err != nil {
			return Comparison{}, fmt.Errorf("read comparison run %q: %w", path, err)
		}
		if firstPath, exists := seenRunIDs[run.ID]; exists {
			return Comparison{}, fmt.Errorf("duplicate run_id %q from %q and %q", run.ID, firstPath, run.Path)
		}
		seenRunIDs[run.ID] = run.Path
		runs = append(runs, run)
	}
	comparison := Comparison{
		SchemaVersion: ReportSchemaVersion,
		BaselineRunID: runs[0].ID,
		Runs:          runs,
		Differences:   comparisonDifferences(runs),
		Pairwise:      make([]PairwiseComparison, 0, len(runs)-1),
		RepeatGroups:  buildRepeatGroups(runs),
	}
	for _, candidate := range runs[1:] {
		pairwise, err := comparePair(runs[0], candidate)
		if err != nil {
			return Comparison{}, err
		}
		comparison.Pairwise = append(comparison.Pairwise, pairwise)
	}
	return comparison, nil
}
