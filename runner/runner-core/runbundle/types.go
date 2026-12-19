package runbundle

import (
	"time"

	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/testassets"
)

const SchemaVersionV1 = "1.0"

type SourceKind string

const (
	SourceKindLocalFiles  SourceKind = "local_files"
	SourceKindCatalogRefs SourceKind = "catalog_refs"
	SourceKindRunSnapshot SourceKind = "run_snapshot"
)

type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityPublic  Visibility = "public"
)

type Bundle struct {
	SchemaVersion    string           `json:"schema_version"`
	BundleID         string           `json:"bundle_id"`
	CreatedAt        time.Time        `json:"created_at"`
	Source           Source           `json:"source"`
	ResolvedSnapshot ResolvedSnapshot `json:"resolved_snapshot"`
	Integrity        *Integrity       `json:"integrity,omitempty"`
}

type Source struct {
	Kind                   SourceKind      `json:"kind"`
	SubmitProjectID        string          `json:"submit_project_id,omitempty"`
	CatalogRefs            *CatalogRefs    `json:"catalog_refs,omitempty"`
	OriginRunID            string          `json:"origin_run_id,omitempty"`
	SuiteGit               *SuiteGitRef    `json:"suite_git,omitempty"`
	Suites                 []SuiteSource   `json:"suites,omitempty"`
	Selections             []SelectionLock `json:"selections,omitempty"`
	ResumeSourceBundleHash string          `json:"resume_source_bundle_hash,omitempty"`
	ResumeBundleHashMatch  *bool           `json:"resume_bundle_hash_match,omitempty"`
}

type CatalogRefs struct {
	Suite           *CatalogRef `json:"suite,omitempty"`
	AgentDefinition *CatalogRef `json:"agent_definition,omitempty"`
	AgentConfig     *CatalogRef `json:"agent_config,omitempty"`
	EvalConfig      *CatalogRef `json:"eval_config,omitempty"`
}

type CatalogRef struct {
	ResourceID string     `json:"resource_id"`
	Version    int        `json:"version"`
	ProjectID  string     `json:"project_id"`
	Visibility Visibility `json:"visibility,omitempty"`
}

type SuiteGitRef struct {
	RepoURL        string `json:"repo_url"`
	ResolvedCommit string `json:"resolved_commit"`
	Subdir         string `json:"subdir,omitempty"`
}

type SuiteSource struct {
	Name       string            `json:"name"`
	Path       string            `json:"path,omitempty"`
	Git        *SuiteGitRef      `json:"git,omitempty"`
	Provenance *SourceProvenance `json:"provenance,omitempty"`
}

type ResolvedSnapshot struct {
	Name        string         `json:"name"`
	Execution   Execution      `json:"execution"`
	Agent       Agent          `json:"agent"`
	RunDefaults RunDefault     `json:"run_defaults"`
	Cases       []Case         `json:"cases"`
	Instances   []InstanceSpec `json:"instances"`
}

type ExecutionMode string

const (
	ExecutionModeFull      ExecutionMode = "full"
	ExecutionModeDryRun    ExecutionMode = "dry_run"
	ExecutionModeOracleRun ExecutionMode = "oracle_run"
)

type Execution struct {
	Mode                  ExecutionMode   `json:"mode"`
	MaxConcurrency        int             `json:"max_concurrency"`
	FailFast              bool            `json:"fail_fast"`
	RetryCount            int             `json:"retry_count"`
	InstanceTimeoutSecond int             `json:"instance_timeout_seconds"`
	SamplesPerCase        int             `json:"samples_per_case"`
	AgentBudget           *AgentBudget    `json:"agent_budget,omitempty"`
	TargetPlatform        platform.Target `json:"target_platform,omitempty"`
}

type Agent struct {
	Definition agentdef.DefinitionSnapshot `json:"definition"`
	Config     agentdef.ConfigSpec         `json:"config"`
}

type RunDefault struct {
	Env map[string]string `json:"env"`
	PTY PTY               `json:"pty"`
}

type PTY struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

type Case struct {
	CaseID              string            `json:"case_id"`
	SuiteName           string            `json:"suite_name,omitempty"`
	OriginalCaseID      string            `json:"original_case_id,omitempty"`
	Image               string            `json:"image"`
	PreparedImageID     string            `json:"prepared_image_id,omitempty"`
	ResolvedImageDigest string            `json:"resolved_image_digest,omitempty"`
	TargetPlatform      platform.Target   `json:"target_platform,omitempty"`
	ImagePlatform       platform.Platform `json:"image_platform,omitempty"`
	ImageBuild          *CaseImageBuild   `json:"image_build,omitempty"`
	OracleAssets        *OracleAssets     `json:"oracle_assets,omitempty"`
	InitialPrompt       string            `json:"initial_prompt"`
	AgentCwd            string            `json:"agent_cwd"`
	TestCommand         []string          `json:"test_command"`
	TestCwd             string            `json:"test_cwd"`
	TestTimeoutSecond   int               `json:"test_timeout_seconds"`
	TestAssets          TestAssets        `json:"test_assets"`
	Provenance          *CaseProvenance   `json:"provenance,omitempty"`
}

type InstanceSpec struct {
	InstanceKey string `json:"instance_key"`
	CaseID      string `json:"case_id"`
	CaseOrdinal int    `json:"case_ordinal"`
	SampleIndex int    `json:"sample_index"`
	SampleCount int    `json:"sample_count"`
}

type CaseImageBuild struct {
	Context           BuildContext `json:"context"`
	DockerfileRelPath string       `json:"dockerfile_rel_path"`
}

type Integrity struct {
	BundleHashSHA256 string `json:"bundle_hash_sha256,omitempty"`
}

type TestAssets = testassets.Descriptor
type BuildContext = testassets.Descriptor
type OracleAssets = testassets.Descriptor
