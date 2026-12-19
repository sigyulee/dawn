package runhistory

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

var comparisonCSVHeader = []string{
	"record_type", "baseline_run_id", "candidate_run_id", "run_id", "run_path", "run_name",
	"requested_model", "requested_effort", "execution_profile", "requested_cli_version", "observed_agent_version",
	"scope", "parameter", "value", "suite", "case_id",
	"sample_index", "task_fingerprint", "protocol_fingerprint", "baseline_state", "candidate_state",
	"baseline_grade", "candidate_grade", "delta", "scheduled", "graded", "ungraded", "successes",
	"proportion", "observed_attempts", "missing_attempts", "total",
}

type comparisonCSVRow struct {
	RecordType, BaselineRunID, CandidateRunID, RunID, RunPath, RunName string
	RequestedModel, RequestedEffort, Scope, Parameter, Value           string
	ExecutionProfile, RequestedCLIVersion, ObservedAgentVersion        string
	Suite, CaseID, SampleIndex, TaskFingerprint, ProtocolFingerprint   string
	BaselineState, CandidateState, BaselineGrade, CandidateGrade       string
	Delta, Scheduled, Graded, Ungraded, Successes, Proportion          string
	ObservedAttempts, MissingAttempts, Total                           string
}

func WriteComparisonCSV(writer io.Writer, comparison Comparison) error {
	csvWriter := csv.NewWriter(writer)
	if err := csvWriter.Write(comparisonCSVHeader); err != nil {
		return fmt.Errorf("write comparison CSV header: %w", err)
	}
	for _, row := range comparisonCSVRows(comparison) {
		if err := csvWriter.Write(row.fields()); err != nil {
			return fmt.Errorf("write comparison CSV row: %w", err)
		}
	}
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		return fmt.Errorf("flush comparison CSV: %w", err)
	}
	return nil
}

func comparisonCSVRows(comparison Comparison) []comparisonCSVRow {
	rows := make([]comparisonCSVRow, 0)
	for _, run := range comparison.Runs {
		rows = append(rows, runCSVRows(comparison.BaselineRunID, run)...)
	}
	for _, difference := range comparison.Differences {
		for _, value := range difference.Values {
			rows = append(rows, comparisonCSVRow{RecordType: "difference", BaselineRunID: comparison.BaselineRunID, RunID: value.RunID, Scope: difference.Scope, Parameter: difference.Parameter, Value: optionalCSV(value.Value)})
		}
	}
	for _, pairwise := range comparison.Pairwise {
		rows = append(rows, pairSummaryCSVRows(pairwise)...)
		for _, pair := range pairwise.Pairs {
			rows = append(rows, comparisonCSVRow{
				RecordType: "pair", BaselineRunID: pairwise.BaselineRunID, CandidateRunID: pairwise.CandidateRunID,
				Suite: pair.Suite, CaseID: pair.OriginalCaseID, SampleIndex: strconv.Itoa(pair.SampleIndex),
				TaskFingerprint: pair.TaskFingerprint, ProtocolFingerprint: pair.ProtocolFingerprint,
				BaselineState: string(pair.BaselineState), CandidateState: string(pair.CandidateState),
				BaselineGrade: optionalBoolCSV(pair.BaselineGrade), CandidateGrade: optionalBoolCSV(pair.CandidateGrade), Delta: optionalFloatCSV(pair.Delta),
			})
		}
	}
	for _, group := range comparison.RepeatGroups {
		for _, score := range group.Scores {
			rows = append(rows, comparisonCSVRow{RecordType: "repeat_score", RunID: score.RunID, RunPath: score.Path, Scope: group.PolicyFingerprint, Scheduled: strconv.Itoa(score.Coverage.Scheduled), Graded: strconv.Itoa(score.Coverage.Graded), Ungraded: strconv.Itoa(score.Coverage.Ungraded), Proportion: optionalFloatCSV(score.Proportion)})
		}
		for _, statistic := range []struct {
			name  string
			value *float64
		}{{"mean", group.Distribution.Mean}, {"median", group.Distribution.Median}, {"sample_standard_deviation", group.Distribution.SampleStandardDeviation}} {
			rows = append(rows, comparisonCSVRow{RecordType: "repeat_statistic", Scope: group.PolicyFingerprint, Parameter: statistic.name, Value: optionalFloatCSV(statistic.value), ObservedAttempts: strconv.Itoa(group.Distribution.Count), MissingAttempts: strconv.Itoa(group.Distribution.Missing)})
		}
	}
	return rows
}

func runCSVRows(baselineRunID string, run Run) []comparisonCSVRow {
	base := comparisonCSVRow{RecordType: "run", BaselineRunID: baselineRunID, RunID: run.ID, RunPath: run.Path, RunName: run.Name, RequestedModel: run.Requested.Model, RequestedEffort: run.Requested.Effort, ExecutionProfile: run.Requested.ExecutionProfile, RequestedCLIVersion: run.Requested.CLIVersion, ObservedAgentVersion: strings.Join(run.ObservedAgentVersions, ","), Scheduled: strconv.Itoa(run.Grades.Scheduled), Graded: strconv.Itoa(run.Grades.Graded), Ungraded: strconv.Itoa(run.Grades.Ungraded), Successes: strconv.Itoa(run.Success.Successes), Proportion: optionalFloatCSV(run.Success.Proportion)}
	rows := []comparisonCSVRow{
		base,
		{RecordType: "attempt_summary", BaselineRunID: baselineRunID, RunID: run.ID, Parameter: "coverage", Value: string(run.Attempts.Coverage)},
		{RecordType: "attempt_summary", BaselineRunID: baselineRunID, RunID: run.ID, Parameter: "current_attempts", Value: strconv.Itoa(run.Attempts.CurrentAttempts)},
		{RecordType: "attempt_summary", BaselineRunID: baselineRunID, RunID: run.ID, Parameter: "carried_attempts", Value: strconv.Itoa(run.Attempts.CarriedAttempts)},
		{RecordType: "attempt_summary", BaselineRunID: baselineRunID, RunID: run.ID, Parameter: "cached_input_percentage", Value: optionalFloatCSV(run.Attempts.Cache.Percentage), ObservedAttempts: strconv.Itoa(run.Attempts.Cache.ObservedAttempts), MissingAttempts: strconv.Itoa(run.Attempts.Cache.MissingAttempts)},
	}
	for _, suite := range run.Suites {
		rows = append(rows, comparisonCSVRow{RecordType: "suite", BaselineRunID: baselineRunID, RunID: run.ID, Suite: suite.Name, Scheduled: strconv.Itoa(suite.Scheduled), Graded: strconv.Itoa(suite.Graded), Ungraded: strconv.Itoa(suite.Ungraded), Successes: strconv.Itoa(suite.Success.Successes), Proportion: optionalFloatCSV(suite.Success.Proportion)})
	}
	metrics := []struct {
		name  string
		value ObservedTotal
	}{
		{"input_tokens", run.Attempts.InputTokens}, {"output_tokens", run.Attempts.OutputTokens},
		{"cached_input_tokens", run.Attempts.CachedInputTokens}, {"total_tokens", run.Attempts.TotalTokens},
		{"tool_calls", run.Attempts.ToolCalls}, {"reasoning_output_tokens", run.Attempts.ReasoningOutputTokens},
		{"provisioning_ms", run.Attempts.Timings.Provisioning},
		{"agent_ms", run.Attempts.Timings.Agent}, {"grader_ms", run.Attempts.Timings.Grader},
	}
	for _, metric := range metrics {
		rows = append(rows, comparisonCSVRow{RecordType: "attempt_metric", BaselineRunID: baselineRunID, RunID: run.ID, Parameter: metric.name, Total: optionalIntCSV(metric.value.Value), ObservedAttempts: strconv.Itoa(metric.value.ObservedAttempts), MissingAttempts: strconv.Itoa(metric.value.MissingAttempts)})
	}
	for _, artifact := range run.Artifacts {
		rows = append(rows, comparisonCSVRow{RecordType: "artifact", BaselineRunID: baselineRunID, RunID: run.ID, Scope: artifact.InstanceID + "/" + artifact.AttemptID, Parameter: artifact.Role, Value: artifact.Path, Total: strconv.FormatInt(artifact.ByteSize, 10)})
	}
	for _, record := range run.Attempts.Records {
		source := ""
		if record.Source != nil {
			source = record.Source.RunID + "/" + record.Source.InstanceID + "/" + record.Source.AttemptID
		}
		rows = append(rows, comparisonCSVRow{RecordType: "attempt", BaselineRunID: baselineRunID, RunID: run.ID, Scope: record.InstanceID + "/" + record.AttemptID, Parameter: record.Kind, Value: source, CandidateState: string(record.FinalState)})
	}
	return rows
}

func pairSummaryCSVRows(pairwise PairwiseComparison) []comparisonCSVRow {
	metrics := []struct {
		name  string
		value string
	}{
		{"matched_samples", strconv.Itoa(pairwise.MatchedSamples)}, {"matched_graded", strconv.Itoa(pairwise.MatchedGraded)},
		{"baseline_ungraded", strconv.Itoa(pairwise.BaselineUngraded)}, {"candidate_ungraded", strconv.Itoa(pairwise.CandidateUngraded)},
		{"both_ungraded", strconv.Itoa(pairwise.BothUngraded)}, {"baseline_only", strconv.Itoa(pairwise.BaselineOnly)},
		{"candidate_only", strconv.Itoa(pairwise.CandidateOnly)}, {"baseline_identity_missing", strconv.Itoa(pairwise.BaselineIdentityMissing)},
		{"candidate_identity_missing", strconv.Itoa(pairwise.CandidateIdentityMissing)}, {"pass_to_pass", strconv.Itoa(pairwise.Transitions.PassToPass)},
		{"pass_to_fail", strconv.Itoa(pairwise.Transitions.PassToFail)}, {"fail_to_pass", strconv.Itoa(pairwise.Transitions.FailToPass)},
		{"fail_to_fail", strconv.Itoa(pairwise.Transitions.FailToFail)}, {"paired_delta", optionalFloatCSV(pairwise.PairedDelta)},
	}
	if pairwise.McNemar != nil {
		metrics = append(metrics, struct {
			name  string
			value string
		}{"mcnemar_method", pairwise.McNemar.Method}, struct {
			name  string
			value string
		}{"mcnemar_discordant_pairs", strconv.Itoa(pairwise.McNemar.DiscordantPairs)}, struct {
			name  string
			value string
		}{"mcnemar_p_value", strconv.FormatFloat(pairwise.McNemar.PValue, 'g', -1, 64)})
	}
	rows := make([]comparisonCSVRow, 0, len(metrics))
	for _, metric := range metrics {
		row := comparisonCSVRow{RecordType: "pair_summary", BaselineRunID: pairwise.BaselineRunID, CandidateRunID: pairwise.CandidateRunID, Parameter: metric.name, Value: metric.value}
		if metric.name == "paired_delta" {
			row.Delta = metric.value
			row.Value = ""
		}
		rows = append(rows, row)
	}
	return rows
}

func (row comparisonCSVRow) fields() []string {
	values := []string{row.RecordType, row.BaselineRunID, row.CandidateRunID, row.RunID, row.RunPath, row.RunName, row.RequestedModel, row.RequestedEffort, row.ExecutionProfile, row.RequestedCLIVersion, row.ObservedAgentVersion, row.Scope, row.Parameter, row.Value, row.Suite, row.CaseID, row.SampleIndex, row.TaskFingerprint, row.ProtocolFingerprint, row.BaselineState, row.CandidateState, row.BaselineGrade, row.CandidateGrade, row.Delta, row.Scheduled, row.Graded, row.Ungraded, row.Successes, row.Proportion, row.ObservedAttempts, row.MissingAttempts, row.Total}
	for _, index := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 17, 18, 19, 20, 21, 22} {
		values[index] = safeCSVCell(values[index])
	}
	return values
}

func safeCSVCell(value string) string {
	value = neutralizeTerminalControls(value)
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}

func optionalCSV(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func optionalBoolCSV(value *bool) string {
	if value == nil {
		return ""
	}
	return strconv.FormatBool(*value)
}

func optionalFloatCSV(value *float64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatFloat(*value, 'g', -1, 64)
}

func optionalIntCSV(value *int64) string {
	if value == nil {
		return ""
	}
	return strconv.FormatInt(*value, 10)
}
