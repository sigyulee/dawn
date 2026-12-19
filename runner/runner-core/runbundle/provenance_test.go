package runbundle

import (
	"strings"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/platform"
)

func TestCaseProvenanceFingerprintsSeparateTaskContentFromProtocol(t *testing.T) {
	// Given
	base := validBundle().ResolvedSnapshot.Cases[0]
	input := validCaseProvenanceInput(base)

	// When
	withFingerprints, err := NewCaseProvenance(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Case.TestTimeoutSecond++
	changedProtocol, err := NewCaseProvenance(input)
	if err != nil {
		t.Fatal(err)
	}

	// Then
	if withFingerprints.TaskContentFingerprintSHA256 == "" || withFingerprints.ProtocolFingerprintSHA256 == "" {
		t.Fatal("provenance fingerprints were not populated")
	}
	if withFingerprints.TaskContentFingerprintSHA256 != changedProtocol.TaskContentFingerprintSHA256 {
		t.Fatal("protocol setting changed task-content identity")
	}
	if withFingerprints.ProtocolFingerprintSHA256 == changedProtocol.ProtocolFingerprintSHA256 {
		t.Fatal("protocol setting did not change protocol identity")
	}
}

func TestCaseProvenance_uses_effective_platform_not_requested_alias_for_protocol_identity(t *testing.T) {
	// Given
	base := validBundle().ResolvedSnapshot.Cases[0]
	base.PreparedImageID = "sha256:" + strings.Repeat("a", 64)
	base.ResolvedImageDigest = "ghcr.io/acme/repo@sha256:" + strings.Repeat("b", 64)
	base.ImagePlatform = platform.PlatformLinuxARM64
	base.TargetPlatform = platform.TargetAuto
	autoInput := validCaseProvenanceInput(base)
	explicitInput := autoInput
	explicitInput.Case.TargetPlatform = platform.Target(platform.PlatformLinuxARM64)
	amdInput := autoInput
	amdInput.Case.ImagePlatform = platform.PlatformLinuxAMD64
	amdInput.Case.ResolvedImageDigest = "ghcr.io/acme/repo@sha256:" + strings.Repeat("c", 64)

	// When
	auto, err := NewCaseProvenance(autoInput)
	if err != nil {
		t.Fatalf("auto provenance: %v", err)
	}
	explicit, err := NewCaseProvenance(explicitInput)
	if err != nil {
		t.Fatalf("explicit provenance: %v", err)
	}
	amd, err := NewCaseProvenance(amdInput)
	if err != nil {
		t.Fatalf("amd provenance: %v", err)
	}

	// Then
	if auto.ProtocolFingerprintSHA256 != explicit.ProtocolFingerprintSHA256 {
		t.Fatal("auto and explicit native target produced different comparable protocol identity")
	}
	if auto.TaskContentFingerprintSHA256 != amd.TaskContentFingerprintSHA256 {
		t.Fatal("effective runtime platform corrupted task-content identity")
	}
	if auto.ProtocolFingerprintSHA256 == amd.ProtocolFingerprintSHA256 {
		t.Fatal("different effective image platform/digest did not change protocol identity")
	}
	t.Logf("task=%s auto_native_protocol=%s explicit_native_protocol=%s amd64_protocol=%s", auto.TaskContentFingerprintSHA256, auto.ProtocolFingerprintSHA256, explicit.ProtocolFingerprintSHA256, amd.ProtocolFingerprintSHA256)
}

func TestCaseProvenanceTaskIdentityExcludesRunConfigurationAndOracleMetadata(t *testing.T) {
	// Given
	firstBundle := validBundle()
	secondBundle := validBundle()
	secondBundle.BundleID = "bun_different"
	secondBundle.CreatedAt = secondBundle.CreatedAt.Add(24 * time.Hour)
	secondBundle.ResolvedSnapshot.Agent.Config.Input["model"] = "different-model"
	firstInput := validCaseProvenanceInput(firstBundle.ResolvedSnapshot.Cases[0])
	secondInput := validCaseProvenanceInput(secondBundle.ResolvedSnapshot.Cases[0])
	secondInput.OracleSHA256 = strings.Repeat("7", 64)

	// When
	first, err := NewCaseProvenance(firstInput)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewCaseProvenance(secondInput)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if first.TaskContentFingerprintSHA256 != second.TaskContentFingerprintSHA256 || first.ProtocolFingerprintSHA256 != second.ProtocolFingerprintSHA256 {
		t.Fatal("run configuration or review-only oracle metadata changed comparison identity")
	}
}

func TestValidateRejectsTamperedCaseProvenanceFingerprint(t *testing.T) {
	// Given
	bundle := validBundle()
	provenance, err := NewCaseProvenance(validCaseProvenanceInput(bundle.ResolvedSnapshot.Cases[0]))
	if err != nil {
		t.Fatal(err)
	}
	bundle.ResolvedSnapshot.Cases[0].Provenance = &provenance
	bundle.ResolvedSnapshot.Cases[0].Provenance.PromptSHA256 = strings.Repeat("f", 64)

	// When
	err = Validate(bundle)

	// Then
	if err == nil || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("tampered provenance was accepted: %v", err)
	}
}

func TestValidateRejectsEveryTamperedBundledProvenanceBinding(t *testing.T) {
	mutations := []struct {
		name   string
		mutate func(*CaseProvenance)
	}{
		{name: "tests hash", mutate: func(value *CaseProvenance) { value.TestsSHA256 = strings.Repeat("a", 64) }},
		{name: "grader hash", mutate: func(value *CaseProvenance) { value.GraderSHA256 = strings.Repeat("b", 64) }},
		{name: "environment hash", mutate: func(value *CaseProvenance) { value.EnvironmentSHA256 = strings.Repeat("c", 64) }},
		{name: "protocol controls", mutate: func(value *CaseProvenance) { value.Protocol.TestCwd = "/different" }},
		{name: "task fingerprint", mutate: func(value *CaseProvenance) { value.TaskContentFingerprintSHA256 = strings.Repeat("d", 64) }},
		{name: "protocol fingerprint", mutate: func(value *CaseProvenance) { value.ProtocolFingerprintSHA256 = strings.Repeat("e", 64) }},
	}
	for _, test := range mutations {
		t.Run(test.name, func(t *testing.T) {
			// Given
			bundle := validBundle()
			provenance, err := NewCaseProvenance(validCaseProvenanceInput(bundle.ResolvedSnapshot.Cases[0]))
			if err != nil {
				t.Fatal(err)
			}
			test.mutate(&provenance)
			bundle.ResolvedSnapshot.Cases[0].Provenance = &provenance

			// When
			err = Validate(bundle)

			// Then
			if err == nil {
				t.Fatal("tampered bundled provenance was accepted")
			}
		})
	}
}

func TestValidateAcceptsSelectionLockBoundToCompiledCaseIdentity(t *testing.T) {
	// Given
	bundle := validBundle()
	provenance, err := NewCaseProvenance(validCaseProvenanceInput(bundle.ResolvedSnapshot.Cases[0]))
	if err != nil {
		t.Fatal(err)
	}
	bundle.ResolvedSnapshot.Cases[0].Provenance = &provenance
	lock := validSelectionLock()
	lock.Cases[0].TaskContentFingerprintSHA256 = provenance.TaskContentFingerprintSHA256
	lock.Cases[0].ProtocolFingerprintSHA256 = provenance.ProtocolFingerprintSHA256
	bundle.Source.Selections = []SelectionLock{lock}

	// When
	err = Validate(bundle)

	// Then
	if err != nil {
		t.Fatalf("valid bound selection identity was rejected: %v", err)
	}
}

func TestSelectionBindingsAllowOrdinaryCasesAlongsideSelectedCases(t *testing.T) {
	// Given
	selectedCase := validBundle().ResolvedSnapshot.Cases[0]
	selectedProvenance, err := NewCaseProvenance(validCaseProvenanceInput(selectedCase))
	if err != nil {
		t.Fatal(err)
	}
	selectedCase.Provenance = &selectedProvenance
	ordinaryCase := selectedCase
	ordinaryInput := validCaseProvenanceInput(ordinaryCase)
	ordinaryInput.Source = SourceProvenance{Kind: SourceProvenanceLocal, ContentSHA256: strings.Repeat("0", 64)}
	ordinaryInput.OriginalSuite = "ordinary"
	ordinaryInput.OriginalCaseID = "ordinary-case"
	ordinaryProvenance, err := NewCaseProvenance(ordinaryInput)
	if err != nil {
		t.Fatal(err)
	}
	ordinaryCase.Provenance = &ordinaryProvenance
	lock := validSelectionLock()

	// When
	err = validateSelectionBindings([]SelectionLock{lock}, []Case{selectedCase, ordinaryCase})

	// Then
	if err != nil {
		t.Fatalf("ordinary case was forced into unrelated selection lock: %v", err)
	}
}

func TestSelectionLockRejectsLocalPathsAndTamperedContent(t *testing.T) {
	// Given
	lock := validSelectionLock()
	lock.Source.RepositoryURL = "/private/source/repo"

	// When
	err := ValidateSelectionLock(lock)

	// Then
	if err == nil || !strings.Contains(err.Error(), "repository_url") {
		t.Fatalf("local path entered canonical selection provenance: %v", err)
	}

	lock = validSelectionLock()
	lock.Cases[0].ContentSHA256 = strings.Repeat("z", 64)
	if err := ValidateSelectionLock(lock); err == nil || !strings.Contains(err.Error(), "content_sha256") {
		t.Fatalf("invalid selected content hash was accepted: %v", err)
	}
}

func TestSelectionLockRejectsUnsafeOriginalIdentity(t *testing.T) {
	// Given
	lock := validSelectionLock()
	lock.Cases[0].Suite = "../escape"

	// When
	err := ValidateSelectionLock(lock)

	// Then
	if err == nil || !strings.Contains(err.Error(), "suite") {
		t.Fatalf("unsafe original identity was accepted: %v", err)
	}
}

func TestValidateRejectsDuplicateCaseAcrossSelectionLocks(t *testing.T) {
	// Given
	bundle := validBundle()
	lock := validSelectionLock()
	bundle.Source.Selections = []SelectionLock{lock, lock}

	// When
	err := Validate(bundle)

	// Then
	if err == nil || !strings.Contains(err.Error(), "duplicate selected case") {
		t.Fatalf("duplicate selected case was accepted: %v", err)
	}
}

func TestValidateRejectsSuiteSourceWhoseProvenanceDisagreesWithGit(t *testing.T) {
	// Given
	bundle := validBundle()
	bundle.Source.Suites = []SuiteSource{{
		Name:       "smoke",
		Git:        &SuiteGitRef{RepoURL: "https://github.com/example/suites", ResolvedCommit: strings.Repeat("a", 40), Subdir: "smoke"},
		Provenance: &SourceProvenance{Kind: SourceProvenanceGit, RepositoryURL: "https://github.com/example/suites", Revision: strings.Repeat("b", 40)},
	}}

	// When
	err := Validate(bundle)

	// Then
	if err == nil || !strings.Contains(err.Error(), "provenance") {
		t.Fatalf("disagreeing suite source provenance was accepted: %v", err)
	}
}

func TestCloneForRerunExactPreservesSelectionIdentity(t *testing.T) {
	// Given
	bundle := validBundle()
	lock := validSelectionLock()
	bundle.Source.Selections = []SelectionLock{lock}
	provenance, err := NewCaseProvenance(validCaseProvenanceInput(bundle.ResolvedSnapshot.Cases[0]))
	if err != nil {
		t.Fatal(err)
	}
	bundle.ResolvedSnapshot.Cases[0].Provenance = &provenance

	// When
	cloned := CloneForRerunExact(bundle, "bun_other", time.Date(2026, 9, 13, 0, 0, 0, 0, time.UTC), "run_other")
	bundle.Source.Selections[0].Cases[0].CaseID = "mutated"
	bundle.ResolvedSnapshot.Cases[0].Provenance.OriginalCaseID = "mutated"

	// Then
	if len(cloned.Source.Selections) != 1 || cloned.Source.Selections[0].Cases[0].CaseID != "repo-build" {
		t.Fatal("selection lock was not deeply preserved")
	}
	if cloned.ResolvedSnapshot.Cases[0].Provenance == nil || cloned.ResolvedSnapshot.Cases[0].Provenance.OriginalCaseID != "repo-build" {
		t.Fatal("case provenance was not deeply preserved")
	}
}

func TestBundleHashCoversSelectionAndCaseProvenance(t *testing.T) {
	// Given
	first := validBundle()
	second := validBundle()
	firstProvenance, err := NewCaseProvenance(validCaseProvenanceInput(first.ResolvedSnapshot.Cases[0]))
	if err != nil {
		t.Fatal(err)
	}
	secondInput := validCaseProvenanceInput(second.ResolvedSnapshot.Cases[0])
	secondInput.Source.Revision = strings.Repeat("f", 40)
	secondProvenance, err := NewCaseProvenance(secondInput)
	if err != nil {
		t.Fatal(err)
	}
	first.ResolvedSnapshot.Cases[0].Provenance = &firstProvenance
	second.ResolvedSnapshot.Cases[0].Provenance = &secondProvenance

	// When
	firstHash, err := HashSHA256(first)
	if err != nil {
		t.Fatal(err)
	}
	secondHash, err := HashSHA256(second)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if firstHash == secondHash {
		t.Fatal("bundle hash ignored case provenance")
	}
}

func validCaseProvenanceInput(testCase Case) CaseProvenanceInput {
	return CaseProvenanceInput{
		Case: testCase,
		Source: SourceProvenance{
			Kind:          SourceProvenanceGit,
			RepositoryURL: "https://github.com/example/suites",
			Revision:      "0123456789abcdef0123456789abcdef01234567",
		},
		OriginalSuite:  "smoke",
		OriginalCaseID: "repo-build",
		AdapterVersion: "dawn-test-suite-v1",
		OracleSHA256:   strings.Repeat("5", 64),
	}
}

func validSelectionLock() SelectionLock {
	return SelectionLock{
		SchemaVersion:         SelectionLockSchemaVersionV1,
		Name:                  "fixture",
		SetName:               "small",
		Source:                validCaseProvenanceInput(Case{}).Source,
		ManifestSHA256:        strings.Repeat("7", 64),
		SelectedContentSHA256: strings.Repeat("8", 64),
		Cases: []SelectionCase{{
			Suite:         "smoke",
			CaseID:        "repo-build",
			ContentSHA256: strings.Repeat("9", 64),
		}},
	}
}
