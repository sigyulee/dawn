package runhistory

import (
	"math"
	"sort"
)

const wilson95Z = 1.959963984540054

type Interval struct {
	Low  float64 `json:"low"`
	High float64 `json:"high"`
}

type Distribution struct {
	Count                   int      `json:"count"`
	Missing                 int      `json:"missing"`
	Mean                    *float64 `json:"mean"`
	Median                  *float64 `json:"median"`
	SampleStandardDeviation *float64 `json:"sample_standard_deviation"`
}

type McNemar struct {
	Method          string  `json:"method"`
	DiscordantPairs int     `json:"discordant_pairs"`
	PValue          float64 `json:"p_value"`
	Assumption      string  `json:"assumption"`
}

func wilson95(successes, total int) *Interval {
	if total <= 0 {
		return nil
	}
	n := float64(total)
	p := float64(successes) / n
	zSquared := wilson95Z * wilson95Z
	center := p + zSquared/(2*n)
	margin := wilson95Z * math.Sqrt((p*(1-p)+zSquared/(4*n))/n)
	denominator := 1 + zSquared/n
	return &Interval{
		Low:  math.Max(0, (center-margin)/denominator),
		High: math.Min(1, (center+margin)/denominator),
	}
}

func summarize(values []float64, missing int) Distribution {
	result := Distribution{Count: len(values), Missing: missing}
	if len(values) == 0 {
		return result
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	var sum float64
	for _, value := range sorted {
		sum += value
	}
	mean := sum / float64(len(sorted))
	median := sorted[len(sorted)/2]
	if len(sorted)%2 == 0 {
		median = (sorted[len(sorted)/2-1] + median) / 2
	}
	result.Mean = &mean
	result.Median = &median
	if len(sorted) < 2 {
		return result
	}
	var squared float64
	for _, value := range sorted {
		delta := value - mean
		squared += delta * delta
	}
	standardDeviation := math.Sqrt(squared / float64(len(sorted)-1))
	result.SampleStandardDeviation = &standardDeviation
	return result
}

func exactMcNemar(passToFail, failToPass int) McNemar {
	discordant := passToFail + failToPass
	result := McNemar{
		Method:          "exact_two_sided_binomial",
		DiscordantPairs: discordant,
		PValue:          1,
		Assumption:      "pairs use original task identity and sample ordinal; repeated samples within a task are not claimed independent",
	}
	if discordant == 0 {
		return result
	}
	limit := min(passToFail, failToPass)
	logs := make([]float64, 0, limit+1)
	maxLog := math.Inf(-1)
	for successes := 0; successes <= limit; successes++ {
		logTerm := logBinomialProbability(discordant, successes)
		logs = append(logs, logTerm)
		maxLog = math.Max(maxLog, logTerm)
	}
	var scaled float64
	for _, value := range logs {
		scaled += math.Exp(value - maxLog)
	}
	result.PValue = math.Min(1, 2*math.Exp(maxLog)*scaled)
	return result
}

func logBinomialProbability(trials, successes int) float64 {
	trialsGamma, _ := math.Lgamma(float64(trials + 1))
	successGamma, _ := math.Lgamma(float64(successes + 1))
	failureGamma, _ := math.Lgamma(float64(trials - successes + 1))
	return trialsGamma - successGamma - failureGamma - float64(trials)*math.Ln2
}
