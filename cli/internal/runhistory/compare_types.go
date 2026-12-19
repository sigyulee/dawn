package runhistory

import "dawn.local/dawn/runner/runner-core/domain"

type Comparison struct {
	SchemaVersion string                `json:"schema_version"`
	BaselineRunID string                `json:"baseline_run_id"`
	Runs          []Run                 `json:"runs"`
	Differences   []ParameterDifference `json:"differences"`
	Pairwise      []PairwiseComparison  `json:"pairwise"`
	RepeatGroups  []RepeatGroup         `json:"repeat_groups"`
}

type ParameterDifference struct {
	Scope     string              `json:"scope"`
	Parameter string              `json:"parameter"`
	Values    []RunParameterValue `json:"values"`
}

type RunParameterValue struct {
	RunID string  `json:"run_id"`
	Value *string `json:"value"`
}

type PairwiseComparison struct {
	BaselineRunID            string            `json:"baseline_run_id"`
	CandidateRunID           string            `json:"candidate_run_id"`
	MatchedSamples           int               `json:"matched_samples"`
	MatchedGraded            int               `json:"matched_graded"`
	BaselineUngraded         int               `json:"baseline_ungraded"`
	CandidateUngraded        int               `json:"candidate_ungraded"`
	BothUngraded             int               `json:"both_ungraded"`
	BaselineOnly             int               `json:"baseline_only"`
	CandidateOnly            int               `json:"candidate_only"`
	BaselineIdentityMissing  int               `json:"baseline_identity_missing"`
	CandidateIdentityMissing int               `json:"candidate_identity_missing"`
	Transitions              GradeTransitions  `json:"grade_transitions"`
	StateTransitions         []StateTransition `json:"state_transitions"`
	PairedDelta              *float64          `json:"paired_delta"`
	McNemar                  *McNemar          `json:"mcnemar"`
	Pairs                    []SamplePair      `json:"pairs"`
}

type GradeTransitions struct {
	PassToPass int `json:"pass_to_pass"`
	PassToFail int `json:"pass_to_fail"`
	FailToPass int `json:"fail_to_pass"`
	FailToFail int `json:"fail_to_fail"`
}

type StateTransition struct {
	Baseline  domain.InstanceState `json:"baseline"`
	Candidate domain.InstanceState `json:"candidate"`
	Count     int                  `json:"count"`
}

type SamplePair struct {
	TaskFingerprint     string               `json:"task_fingerprint"`
	ProtocolFingerprint string               `json:"protocol_fingerprint"`
	Suite               string               `json:"suite"`
	OriginalCaseID      string               `json:"original_case_id"`
	SampleIndex         int                  `json:"sample_index"`
	BaselineState       domain.InstanceState `json:"baseline_state"`
	CandidateState      domain.InstanceState `json:"candidate_state"`
	BaselineGrade       *bool                `json:"baseline_grade"`
	CandidateGrade      *bool                `json:"candidate_grade"`
	Delta               *float64             `json:"delta"`
}

type RepeatGroup struct {
	PolicyFingerprint string                 `json:"policy_fingerprint"`
	Requested         RequestedConfiguration `json:"requested"`
	Scores            []RepeatRunScore       `json:"scores"`
	Distribution      Distribution           `json:"distribution"`
}

type RepeatRunScore struct {
	RunID      string        `json:"run_id"`
	Path       string        `json:"path"`
	Coverage   GradeCoverage `json:"grade_coverage"`
	Proportion *float64      `json:"proportion"`
}
