package runhistory

import (
	"math"
	"testing"
)

func Test_wilson95_returns_hand_checked_intervals_when_zero_all_and_partial_grades(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		successes int
		total     int
		wantLow   float64
		wantHigh  float64
	}{
		{name: "zero of one", successes: 0, total: 1, wantLow: 0, wantHigh: 0.7934506856227626},
		{name: "all of one", successes: 1, total: 1, wantLow: 0.20654931437723742, wantHigh: 1},
		{name: "one of two", successes: 1, total: 2, wantLow: 0.09453120573423074, wantHigh: 0.9054687942657693},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Given: literal successes and denominator with independently calculated bounds.
			// When: the Wilson interval is calculated.
			got := wilson95(tt.successes, tt.total)

			// Then: both 95% bounds match the hand-checked values.
			if got == nil || math.Abs(got.Low-tt.wantLow) > 1e-12 || math.Abs(got.High-tt.wantHigh) > 1e-12 {
				t.Fatalf("wilson95(%d, %d) = %#v, want [%0.15f, %0.15f]", tt.successes, tt.total, got, tt.wantLow, tt.wantHigh)
			}
		})
	}
}

func Test_wilson95_returns_missing_when_no_grade_denominator(t *testing.T) {
	t.Parallel()

	// Given: no actual grades.
	// When: the Wilson interval is calculated.
	got := wilson95(0, 0)

	// Then: there is no fabricated zero interval.
	if got != nil {
		t.Fatalf("wilson95(0, 0) = %#v, want nil", got)
	}
}

func Test_summarize_returns_mean_median_and_sample_standard_deviation(t *testing.T) {
	t.Parallel()

	// Given: three hand-computable run proportions.
	values := []float64{0, 0.5, 1}

	// When: repeat-run distribution statistics are calculated.
	got := summarize(values, 0)

	// Then: mean and median are 0.5 and sample standard deviation is 0.5.
	if got.Count != 3 || got.Missing != 0 || got.Mean == nil || *got.Mean != 0.5 || got.Median == nil || *got.Median != 0.5 || got.SampleStandardDeviation == nil || *got.SampleStandardDeviation != 0.5 {
		t.Fatalf("unexpected distribution: %#v", got)
	}
}

func Test_summarize_keeps_standard_deviation_missing_for_one_observation(t *testing.T) {
	t.Parallel()

	// Given: one observed score and one missing score.
	// When: repeat-run distribution statistics are calculated.
	got := summarize([]float64{0.75}, 1)

	// Then: the score is retained but sample standard deviation is null.
	if got.Count != 1 || got.Missing != 1 || got.Mean == nil || *got.Mean != 0.75 || got.SampleStandardDeviation != nil {
		t.Fatalf("unexpected distribution: %#v", got)
	}
}

func Test_exactMcNemar_returns_hand_checked_two_sided_probability(t *testing.T) {
	t.Parallel()

	// Given: three fail-to-pass and one pass-to-fail discordant pairs.
	// When: exact two-sided McNemar metadata is calculated.
	got := exactMcNemar(1, 3)

	// Then: 2 * P[Binomial(4, 0.5) <= 1] is 0.625.
	if got.Method != "exact_two_sided_binomial" || got.DiscordantPairs != 4 || math.Abs(got.PValue-0.625) > 1e-12 {
		t.Fatalf("unexpected McNemar result: %#v", got)
	}
}
