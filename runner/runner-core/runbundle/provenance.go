package runbundle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/platform"
)

// SelectionLockSchemaVersionV1 identifies the first canonical selection lock.
const SelectionLockSchemaVersionV1 = 1

// SourceProvenanceKind distinguishes pinned repositories from local bytes.
type SourceProvenanceKind string

const (
	SourceProvenanceGit   SourceProvenanceKind = "git_repository"
	SourceProvenanceLocal SourceProvenanceKind = "local_content"
)

// SourceProvenance identifies source content without machine-local paths.
type SourceProvenance struct {
	Kind            SourceProvenanceKind `json:"kind"`
	RepositoryURL   string               `json:"repository_url,omitempty"`
	Revision        string               `json:"revision,omitempty"`
	DatasetRevision string               `json:"dataset_revision,omitempty"`
	ContentSHA256   string               `json:"content_sha256,omitempty"`
}

// SelectionLock binds a named set to exact, path-independent source content.
type SelectionLock struct {
	SchemaVersion         int              `json:"schema_version"`
	Name                  string           `json:"name,omitempty"`
	SetName               string           `json:"set_name"`
	Source                SourceProvenance `json:"source"`
	ManifestSHA256        string           `json:"manifest_sha256"`
	SelectedContentSHA256 string           `json:"selected_content_sha256"`
	Cases                 []SelectionCase  `json:"cases"`
}

// SelectionCase identifies one selected upstream case and its content digest.
type SelectionCase struct {
	Suite                        string `json:"suite"`
	CaseID                       string `json:"case_id"`
	ContentSHA256                string `json:"content_sha256"`
	TaskContentFingerprintSHA256 string `json:"task_content_fingerprint_sha256,omitempty"`
	ProtocolFingerprintSHA256    string `json:"protocol_fingerprint_sha256,omitempty"`
}

// ProtocolControls contains case-level grader controls, separate from task content.
type ProtocolControls struct {
	TestCommand         []string          `json:"test_command"`
	AgentCwd            string            `json:"agent_cwd"`
	TestCwd             string            `json:"test_cwd"`
	TestTimeoutSeconds  int               `json:"test_timeout_seconds"`
	ImagePlatform       platform.Platform `json:"image_platform,omitempty"`
	ResolvedImageDigest string            `json:"resolved_image_digest,omitempty"`
}

// CaseProvenance binds bundle-visible assets to task and protocol identities.
type CaseProvenance struct {
	Source                       SourceProvenance `json:"source"`
	OriginalSuite                string           `json:"original_suite"`
	OriginalCaseID               string           `json:"original_case_id"`
	AdapterVersion               string           `json:"adapter_version"`
	PromptSHA256                 string           `json:"prompt_sha256"`
	TestsSHA256                  string           `json:"tests_sha256"`
	GraderSHA256                 string           `json:"grader_sha256"`
	EnvironmentSHA256            string           `json:"environment_sha256"`
	OracleSHA256                 string           `json:"oracle_sha256,omitempty"`
	ImageDigest                  string           `json:"image_digest,omitempty"`
	Protocol                     ProtocolControls `json:"protocol"`
	TaskContentFingerprintSHA256 string           `json:"task_content_fingerprint_sha256"`
	ProtocolFingerprintSHA256    string           `json:"protocol_fingerprint_sha256"`
}

// CaseProvenanceInput contains the trusted source identity and compiled case.
type CaseProvenanceInput struct {
	Case           Case
	Source         SourceProvenance
	OriginalSuite  string
	OriginalCaseID string
	AdapterVersion string
	OracleSHA256   string
}

// NewCaseProvenance computes hashes from the actual compiled case fields.
func NewCaseProvenance(in CaseProvenanceInput) (CaseProvenance, error) {
	if err := validateSourceProvenance(in.Source); err != nil {
		return CaseProvenance{}, fmt.Errorf("source: %w", err)
	}
	if !safeProvenanceSuite(in.OriginalSuite) || !safeProvenanceLabel(in.OriginalCaseID) {
		return CaseProvenance{}, fmt.Errorf("original suite and case must be safe identifiers")
	}
	if !safeProvenanceID(in.AdapterVersion) {
		return CaseProvenance{}, fmt.Errorf("adapter_version is required")
	}
	oracleHash := strings.TrimSpace(in.OracleSHA256)
	if in.Case.OracleAssets != nil {
		actual := strings.TrimSpace(in.Case.OracleAssets.ArchiveTGZSHA256)
		if oracleHash != "" && oracleHash != actual {
			return CaseProvenance{}, fmt.Errorf("oracle_sha256 does not match oracle assets")
		}
		oracleHash = actual
	}
	if oracleHash != "" && !validSHA256(oracleHash) {
		return CaseProvenance{}, fmt.Errorf("oracle_sha256 must be lowercase hex sha256")
	}
	environmentHash := hashText("image\x00" + strings.TrimSpace(in.Case.Image))
	if in.Case.ImageBuild != nil {
		environmentHash = strings.TrimSpace(in.Case.ImageBuild.Context.ArchiveTGZSHA256)
	}
	provenance := CaseProvenance{
		Source:            in.Source,
		OriginalSuite:     strings.TrimSpace(in.OriginalSuite),
		OriginalCaseID:    strings.TrimSpace(in.OriginalCaseID),
		AdapterVersion:    strings.TrimSpace(in.AdapterVersion),
		PromptSHA256:      hashText(in.Case.InitialPrompt),
		TestsSHA256:       strings.TrimSpace(in.Case.TestAssets.ArchiveTGZSHA256),
		GraderSHA256:      strings.TrimSpace(in.Case.TestAssets.ArchiveTGZSHA256),
		EnvironmentSHA256: environmentHash,
		OracleSHA256:      oracleHash,
		ImageDigest:       imageDigest(in.Case.Image),
		Protocol: ProtocolControls{
			TestCommand:         append([]string(nil), in.Case.TestCommand...),
			AgentCwd:            in.Case.AgentCwd,
			TestCwd:             in.Case.TestCwd,
			TestTimeoutSeconds:  in.Case.TestTimeoutSecond,
			ImagePlatform:       in.Case.ImagePlatform,
			ResolvedImageDigest: strings.TrimSpace(in.Case.ResolvedImageDigest),
		},
	}
	if !validSHA256(provenance.TestsSHA256) || !validSHA256(provenance.EnvironmentSHA256) {
		return CaseProvenance{}, fmt.Errorf("case asset hashes must be lowercase hex sha256")
	}
	taskIdentity := struct {
		Source            SourceProvenance `json:"source"`
		OriginalSuite     string           `json:"original_suite"`
		OriginalCaseID    string           `json:"original_case_id"`
		AdapterVersion    string           `json:"adapter_version"`
		PromptSHA256      string           `json:"prompt_sha256"`
		TestsSHA256       string           `json:"tests_sha256"`
		GraderSHA256      string           `json:"grader_sha256"`
		EnvironmentSHA256 string           `json:"environment_sha256"`
		ImageDigest       string           `json:"image_digest,omitempty"`
	}{provenance.Source, provenance.OriginalSuite, provenance.OriginalCaseID, provenance.AdapterVersion, provenance.PromptSHA256, provenance.TestsSHA256, provenance.GraderSHA256, provenance.EnvironmentSHA256, provenance.ImageDigest}
	var err error
	provenance.TaskContentFingerprintSHA256, err = hashJSON(taskIdentity)
	if err != nil {
		return CaseProvenance{}, err
	}
	provenance.ProtocolFingerprintSHA256, err = hashJSON(provenance.Protocol)
	if err != nil {
		return CaseProvenance{}, err
	}
	return provenance, nil
}

func hashJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("marshal provenance identity: %w", err)
	}
	return hashBytes(data), nil
}

func hashText(value string) string { return hashBytes([]byte(value)) }

func hashBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == strings.ToLower(value)
}

func imageDigest(image string) string {
	trimmed := strings.TrimSpace(image)
	if strings.HasPrefix(trimmed, "sha256:") {
		return trimmed
	}
	if index := strings.LastIndex(trimmed, "@sha256:"); index >= 0 {
		return trimmed[index+1:]
	}
	return ""
}
