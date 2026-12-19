package runhistory

import (
	"time"

	"dawn.local/dawn/runner/runner-core/domain"
)

const ReportSchemaVersion = "dawn.runhistory/v1"

type History struct {
	SchemaVersion string        `json:"schema_version"`
	Root          string        `json:"root"`
	Runs          []Run         `json:"runs"`
	Errors        []ReadFailure `json:"errors"`
}

type Run struct {
	SchemaVersion                string                 `json:"schema_version"`
	ID                           string                 `json:"run_id"`
	Path                         string                 `json:"path"`
	Name                         string                 `json:"name"`
	CreatedAt                    time.Time              `json:"created_at"`
	StartedAt                    *time.Time             `json:"started_at"`
	EndedAt                      *time.Time             `json:"ended_at"`
	State                        domain.RunState        `json:"state"`
	Requested                    RequestedConfiguration `json:"requested"`
	Execution                    ExecutionParameters    `json:"execution"`
	Grades                       GradeCoverage          `json:"grade_coverage"`
	Success                      SuccessRate            `json:"success"`
	Suites                       []SuiteSummary         `json:"suites"`
	Cases                        []CaseSummary          `json:"cases"`
	Attempts                     AttemptSummary         `json:"attempts"`
	Timing                       RunTiming              `json:"timing"`
	ResolvedModels               []string               `json:"resolved_models"`
	ResolvedPlatforms            []string               `json:"resolved_platforms"`
	ObservedAgentVersions        []string               `json:"observed_agent_versions"`
	ObservedAgentVersionCoverage FieldCoverage          `json:"observed_agent_version_coverage"`
	Artifacts                    []ArtifactReference    `json:"artifacts"`
}

type RequestedConfiguration struct {
	AgentDefinition  string `json:"agent_definition"`
	AgentConfig      string `json:"agent_config"`
	Model            string `json:"model"`
	Effort           string `json:"effort"`
	ExecutionProfile string `json:"execution_profile"`
	CLIVersion       string `json:"cli_version"`
}

type FieldCoverage struct {
	Observed int `json:"observed"`
	Missing  int `json:"missing"`
}

type ExecutionParameters struct {
	Mode                   string       `json:"mode"`
	MaxConcurrency         int          `json:"max_concurrency"`
	FailFast               bool         `json:"fail_fast"`
	RetryCount             int          `json:"retry_count"`
	InstanceTimeoutSeconds int          `json:"instance_timeout_seconds"`
	SamplesPerCase         int          `json:"samples_per_case"`
	AgentBudget            *AgentBudget `json:"agent_budget"`
	RequestedPlatform      string       `json:"requested_platform"`
}

type AgentBudget struct {
	DeadlineSeconds      int   `json:"deadline_seconds"`
	ObservedInputTokens  int64 `json:"observed_input_tokens"`
	ObservedOutputTokens int64 `json:"observed_output_tokens"`
	ObservedTotalTokens  int64 `json:"observed_total_tokens"`
}

type GradeCoverage struct {
	Scheduled int `json:"scheduled"`
	Graded    int `json:"graded"`
	Ungraded  int `json:"ungraded"`
}

type SuccessRate struct {
	Successes  int       `json:"successes"`
	Total      int       `json:"total"`
	Proportion *float64  `json:"proportion"`
	Wilson95   *Interval `json:"wilson_95"`
}

type StateCount struct {
	State domain.InstanceState `json:"state"`
	Count int                  `json:"count"`
}

type SuiteSummary struct {
	Name      string       `json:"name"`
	Scheduled int          `json:"scheduled"`
	Graded    int          `json:"graded"`
	Ungraded  int          `json:"ungraded"`
	States    []StateCount `json:"states"`
	Success   SuccessRate  `json:"success"`
}

type CaseSummary struct {
	CaseID    string       `json:"case_id"`
	Suite     string       `json:"suite"`
	Identity  CaseIdentity `json:"identity"`
	Scheduled int          `json:"scheduled"`
	Graded    int          `json:"graded"`
	Ungraded  int          `json:"ungraded"`
	States    []StateCount `json:"states"`
	Success   SuccessRate  `json:"success"`
	Samples   []Sample     `json:"samples"`
}

type Sample struct {
	InstanceID           string               `json:"instance_id"`
	InstanceKey          string               `json:"instance_key"`
	SampleIndex          int                  `json:"sample_index"`
	State                domain.InstanceState `json:"state"`
	Grade                *bool                `json:"grade"`
	InfraFailureReason   *string              `json:"infra_failure_reason"`
	RuntimeMS            int64                `json:"runtime_ms"`
	ActualPlatform       *string              `json:"actual_platform"`
	ObservedAgentVersion *string              `json:"observed_agent_version"`
}

type CaseIdentity struct {
	Available           bool               `json:"available"`
	TaskFingerprint     string             `json:"task_fingerprint"`
	ProtocolFingerprint string             `json:"protocol_fingerprint"`
	OriginalSuite       string             `json:"original_suite"`
	OriginalCaseID      string             `json:"original_case_id"`
	AdapterVersion      string             `json:"adapter_version"`
	Source              SourceIdentity     `json:"source"`
	Content             ContentIdentity    `json:"content"`
	Protocol            ProtocolParameters `json:"protocol"`
}

type SourceIdentity struct {
	Kind            string `json:"kind"`
	RepositoryURL   string `json:"repository_url"`
	Revision        string `json:"revision"`
	DatasetRevision string `json:"dataset_revision"`
	ContentSHA256   string `json:"content_sha256"`
}

type ContentIdentity struct {
	PromptSHA256      string `json:"prompt_sha256"`
	TestsSHA256       string `json:"tests_sha256"`
	GraderSHA256      string `json:"grader_sha256"`
	EnvironmentSHA256 string `json:"environment_sha256"`
	ImageDigest       string `json:"image_digest"`
}

type ProtocolParameters struct {
	TestCommand         []string `json:"test_command"`
	AgentCwd            string   `json:"agent_cwd"`
	TestCwd             string   `json:"test_cwd"`
	TestTimeoutSeconds  int      `json:"test_timeout_seconds"`
	EffectivePlatform   *string  `json:"effective_platform"`
	ResolvedImageDigest string   `json:"resolved_image_digest"`
}

type RunTiming struct {
	WallMS      *int64            `json:"wall_ms"`
	Preparation PreparationTiming `json:"preparation"`
}

type PreparationTiming struct {
	SourceMS *int64 `json:"source_ms"`
	ImageMS  *int64 `json:"image_ms"`
}
