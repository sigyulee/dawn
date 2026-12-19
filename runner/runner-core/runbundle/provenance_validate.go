package runbundle

import (
	"fmt"
	"net/url"
	"path"
	"reflect"
	"strings"
)

// ValidateSelectionLock verifies canonical source, content, and case identities.
func ValidateSelectionLock(lock SelectionLock) error {
	if lock.SchemaVersion != SelectionLockSchemaVersionV1 {
		return fmt.Errorf("schema_version must be %d", SelectionLockSchemaVersionV1)
	}
	if !safeProvenanceID(lock.SetName) {
		return fmt.Errorf("set_name must be a safe identifier")
	}
	if err := validateSourceProvenance(lock.Source); err != nil {
		return fmt.Errorf("source: %w", err)
	}
	if !validSHA256(lock.ManifestSHA256) {
		return fmt.Errorf("manifest_sha256 must be lowercase hex sha256")
	}
	if !validSHA256(lock.SelectedContentSHA256) {
		return fmt.Errorf("selected_content_sha256 must be lowercase hex sha256")
	}
	if len(lock.Cases) == 0 {
		return fmt.Errorf("cases must be non-empty")
	}
	seen := make(map[string]struct{}, len(lock.Cases))
	for index, selected := range lock.Cases {
		if !safeProvenanceID(selected.Suite) || !safeProvenanceID(selected.CaseID) {
			return fmt.Errorf("case[%d] suite and case_id must be safe identifiers", index)
		}
		if !validSHA256(selected.ContentSHA256) {
			return fmt.Errorf("case[%d].content_sha256 must be lowercase hex sha256", index)
		}
		if selected.TaskContentFingerprintSHA256 != "" && !validSHA256(selected.TaskContentFingerprintSHA256) {
			return fmt.Errorf("case[%d].task_content_fingerprint_sha256 must be lowercase hex sha256", index)
		}
		if selected.ProtocolFingerprintSHA256 != "" && !validSHA256(selected.ProtocolFingerprintSHA256) {
			return fmt.Errorf("case[%d].protocol_fingerprint_sha256 must be lowercase hex sha256", index)
		}
		key := selected.Suite + "\x00" + selected.CaseID
		if _, exists := seen[key]; exists {
			return fmt.Errorf("duplicate selected case %q in suite %q", selected.CaseID, selected.Suite)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func validateCaseProvenance(testCase Case, provenance CaseProvenance) error {
	expected, err := NewCaseProvenance(CaseProvenanceInput{Case: testCase, Source: provenance.Source, OriginalSuite: provenance.OriginalSuite, OriginalCaseID: provenance.OriginalCaseID, AdapterVersion: provenance.AdapterVersion, OracleSHA256: provenance.OracleSHA256})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(expected, provenance) {
		if expected.TaskContentFingerprintSHA256 != provenance.TaskContentFingerprintSHA256 {
			return fmt.Errorf("task_content_fingerprint_sha256 does not match bundled case content")
		}
		return fmt.Errorf("provenance hashes or protocol do not match bundled case content")
	}
	return nil
}

func validateSourceProvenance(source SourceProvenance) error {
	switch source.Kind {
	case SourceProvenanceGit:
		parsed, err := url.Parse(source.RepositoryURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || !strings.HasPrefix(parsed.Path, "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return fmt.Errorf("repository_url must be an absolute credential-free https URL")
		}
		if !gitCommitPattern.MatchString(source.Revision) {
			return fmt.Errorf("revision must be a 40-character lowercase hex sha")
		}
		if source.ContentSHA256 != "" {
			return fmt.Errorf("git provenance must not set content_sha256")
		}
		if strings.ContainsAny(source.DatasetRevision, "\x00\r\n") || len(source.DatasetRevision) > 256 {
			return fmt.Errorf("dataset_revision contains unsafe characters or is too long")
		}
	case SourceProvenanceLocal:
		if source.RepositoryURL != "" || source.Revision != "" || source.DatasetRevision != "" {
			return fmt.Errorf("local provenance must not claim repository or dataset revisions")
		}
		if !validSHA256(source.ContentSHA256) {
			return fmt.Errorf("content_sha256 must be lowercase hex sha256")
		}
	default:
		return fmt.Errorf("kind must be %q or %q", SourceProvenanceGit, SourceProvenanceLocal)
	}
	return nil
}

func safeProvenanceID(value string) bool {
	if value == "" || len(value) > 128 || value[0] == '.' || value[0] == '-' {
		return false
	}
	for _, character := range value {
		if character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' || character == '.' || character == '_' || character == '-' {
			continue
		}
		return false
	}
	return true
}

func safeProvenanceLabel(value string) bool {
	trimmed := strings.TrimSpace(value)
	return trimmed != "" && trimmed != "." && trimmed != ".." && len(trimmed) <= 256 && !strings.ContainsAny(trimmed, "/\\\x00\r\n")
}

func safeProvenanceSuite(value string) bool {
	trimmed := strings.TrimSpace(value)
	return trimmed != "" && trimmed != "." && trimmed != ".." && len(trimmed) <= 512 && !strings.ContainsAny(trimmed, "\\\x00\r\n") && !path.IsAbs(trimmed) && path.Clean(trimmed) == trimmed && !strings.HasPrefix(trimmed, "../")
}
