package runbundle

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/testassets"
)

var gitCommitPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)

func Validate(b Bundle) error {
	if strings.TrimSpace(b.SchemaVersion) != SchemaVersionV1 {
		return fmt.Errorf("schema_version must be %q", SchemaVersionV1)
	}
	if strings.TrimSpace(b.BundleID) == "" {
		return fmt.Errorf("bundle_id is required")
	}
	if b.CreatedAt.IsZero() {
		return fmt.Errorf("created_at is required")
	}
	if err := validateSource(b.Source); err != nil {
		return err
	}
	if err := validateResolvedSnapshot(b.ResolvedSnapshot); err != nil {
		return err
	}
	if err := validateSelectionBindings(b.Source.Selections, b.ResolvedSnapshot.Cases); err != nil {
		return fmt.Errorf("source.selections: %w", err)
	}
	return nil
}

func validateSource(src Source) error {
	switch src.Kind {
	case SourceKindLocalFiles, SourceKindCatalogRefs, SourceKindRunSnapshot:
	default:
		return fmt.Errorf("source.kind must be one of %q, %q, %q", SourceKindLocalFiles, SourceKindCatalogRefs, SourceKindRunSnapshot)
	}
	if src.Kind == SourceKindCatalogRefs {
		if src.CatalogRefs == nil {
			return fmt.Errorf("source.catalog_refs is required when source.kind=%q", SourceKindCatalogRefs)
		}
		if err := validateCatalogRefs(*src.CatalogRefs); err != nil {
			return err
		}
	}
	if src.SuiteGit != nil {
		if src.Kind != SourceKindLocalFiles && src.Kind != SourceKindRunSnapshot {
			return fmt.Errorf("source.suite_git requires source.kind=%q or %q", SourceKindLocalFiles, SourceKindRunSnapshot)
		}
		if err := validateSuiteGitRef(*src.SuiteGit); err != nil {
			return fmt.Errorf("source.suite_git: %w", err)
		}
	}
	for index, suite := range src.Suites {
		if strings.TrimSpace(suite.Name) == "" {
			return fmt.Errorf("source.suites[%d].name is required", index)
		}
		if suite.Git != nil {
			if err := validateSuiteGitRef(*suite.Git); err != nil {
				return fmt.Errorf("source.suites[%d].git: %w", index, err)
			}
		}
		if suite.Provenance != nil {
			if err := validateSourceProvenance(*suite.Provenance); err != nil {
				return fmt.Errorf("source.suites[%d].provenance: %w", index, err)
			}
			if suite.Git != nil && (suite.Provenance.Kind != SourceProvenanceGit || suite.Provenance.RepositoryURL != suite.Git.RepoURL || suite.Provenance.Revision != suite.Git.ResolvedCommit) {
				return fmt.Errorf("source.suites[%d].provenance does not match git source", index)
			}
		}
	}
	if len(src.Selections) > 0 && src.Kind != SourceKindLocalFiles && src.Kind != SourceKindRunSnapshot {
		return fmt.Errorf("source.selections require source.kind=%q or %q", SourceKindLocalFiles, SourceKindRunSnapshot)
	}
	seenSelectedCases := make(map[string]struct{})
	for index, lock := range src.Selections {
		if err := ValidateSelectionLock(lock); err != nil {
			return fmt.Errorf("source.selections[%d]: %w", index, err)
		}
		for _, selected := range lock.Cases {
			key := string(lock.Source.Kind) + "\x00" + lock.Source.RepositoryURL + "\x00" + lock.Source.Revision + "\x00" + lock.Source.ContentSHA256 + "\x00" + selected.Suite + "\x00" + selected.CaseID
			if _, exists := seenSelectedCases[key]; exists {
				return fmt.Errorf("source.selections[%d]: duplicate selected case %q in suite %q", index, selected.CaseID, selected.Suite)
			}
			seenSelectedCases[key] = struct{}{}
		}
	}
	return nil
}

func validateSelectionBindings(locks []SelectionLock, cases []Case) error {
	if len(locks) == 0 {
		return nil
	}
	want := make(map[string]SelectionCase)
	for _, lock := range locks {
		for _, selected := range lock.Cases {
			want[selectionCaseKey(lock.Source, selected.Suite, selected.CaseID)] = selected
		}
	}
	seen := make(map[string]struct{}, len(cases))
	for index, testCase := range cases {
		if testCase.Provenance == nil {
			return fmt.Errorf("case[%d] is missing provenance", index)
		}
		key := selectionCaseKey(testCase.Provenance.Source, testCase.Provenance.OriginalSuite, testCase.Provenance.OriginalCaseID)
		selected, exists := want[key]
		if !exists {
			continue
		}
		if selected.TaskContentFingerprintSHA256 != "" && selected.TaskContentFingerprintSHA256 != testCase.Provenance.TaskContentFingerprintSHA256 {
			return fmt.Errorf("case[%d] task content fingerprint does not match selection lock", index)
		}
		if selected.ProtocolFingerprintSHA256 != "" && selected.ProtocolFingerprintSHA256 != testCase.Provenance.ProtocolFingerprintSHA256 {
			return fmt.Errorf("case[%d] protocol fingerprint does not match selection lock", index)
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("selected case %q in suite %q appears more than once", testCase.Provenance.OriginalCaseID, testCase.Provenance.OriginalSuite)
		}
		seen[key] = struct{}{}
	}
	if len(seen) != len(want) {
		return fmt.Errorf("selection locks contain %d cases but bundle contains %d matching cases", len(want), len(seen))
	}
	return nil
}

func selectionCaseKey(source SourceProvenance, suite, caseID string) string {
	return string(source.Kind) + "\x00" + source.RepositoryURL + "\x00" + source.Revision + "\x00" + source.ContentSHA256 + "\x00" + suite + "\x00" + caseID
}

func validateCatalogRefs(refs CatalogRefs) error {
	if refs.Suite == nil || refs.AgentConfig == nil || refs.EvalConfig == nil {
		return fmt.Errorf("catalog_refs suite, agent_config, and eval_config are required")
	}
	if err := validateCatalogRef(*refs.Suite); err != nil {
		return fmt.Errorf("suite ref: %w", err)
	}
	if refs.AgentDefinition != nil {
		if err := validateCatalogRef(*refs.AgentDefinition); err != nil {
			return fmt.Errorf("agent_definition ref: %w", err)
		}
	}
	if err := validateCatalogRef(*refs.AgentConfig); err != nil {
		return fmt.Errorf("agent_config ref: %w", err)
	}
	if err := validateCatalogRef(*refs.EvalConfig); err != nil {
		return fmt.Errorf("eval_config ref: %w", err)
	}
	return nil
}

func validateCatalogRef(ref CatalogRef) error {
	if strings.TrimSpace(ref.ResourceID) == "" {
		return fmt.Errorf("resource_id is required")
	}
	if ref.Version <= 0 {
		return fmt.Errorf("version must be > 0")
	}
	if strings.TrimSpace(ref.ProjectID) == "" {
		return fmt.Errorf("project_id is required")
	}
	if ref.Visibility != "" && ref.Visibility != VisibilityPrivate && ref.Visibility != VisibilityPublic {
		return fmt.Errorf("visibility must be %q or %q", VisibilityPrivate, VisibilityPublic)
	}
	return nil
}

func validateSuiteGitRef(ref SuiteGitRef) error {
	if strings.TrimSpace(ref.RepoURL) == "" {
		return fmt.Errorf("repo_url is required")
	}
	if strings.TrimSpace(ref.ResolvedCommit) == "" {
		return fmt.Errorf("resolved_commit is required")
	}
	if !gitCommitPattern.MatchString(strings.TrimSpace(ref.ResolvedCommit)) {
		return fmt.Errorf("resolved_commit must be a 40-character lowercase hex sha")
	}
	subdir := strings.TrimSpace(ref.Subdir)
	if subdir == "" {
		return nil
	}
	if strings.Contains(subdir, "\\") {
		return fmt.Errorf("subdir must use slash-separated relative paths")
	}
	normalized := path.Clean(subdir)
	if normalized == "." {
		return nil
	}
	if strings.HasPrefix(normalized, "/") {
		return fmt.Errorf("subdir must be relative")
	}
	if normalized == ".." || strings.HasPrefix(normalized, "../") {
		return fmt.Errorf("subdir must not escape the repository")
	}
	return nil
}

func validateResolvedSnapshot(s ResolvedSnapshot) error {
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("resolved_snapshot.name is required")
	}
	switch s.Execution.Mode {
	case ExecutionModeFull, ExecutionModeDryRun, ExecutionModeOracleRun:
	default:
		return fmt.Errorf(
			"resolved_snapshot.execution.mode must be one of %q, %q, %q",
			ExecutionModeFull,
			ExecutionModeDryRun,
			ExecutionModeOracleRun,
		)
	}
	if s.Execution.MaxConcurrency <= 0 {
		return fmt.Errorf("resolved_snapshot.execution.max_concurrency must be > 0")
	}
	if s.Execution.RetryCount < 0 {
		return fmt.Errorf("resolved_snapshot.execution.retry_count must be >= 0")
	}
	if s.Execution.InstanceTimeoutSecond <= 0 {
		return fmt.Errorf("resolved_snapshot.execution.instance_timeout_seconds must be > 0")
	}
	if s.Execution.SamplesPerCase <= 0 {
		return fmt.Errorf("resolved_snapshot.execution.samples_per_case must be > 0")
	}
	executionTarget, err := platform.ParseTarget(string(s.Execution.TargetPlatform))
	if err != nil {
		return fmt.Errorf("resolved_snapshot.execution.target_platform: %w", err)
	}
	if err := validateAgentBudget(s.Execution.AgentBudget); err != nil {
		return fmt.Errorf("resolved_snapshot.execution.agent_budget: %w", err)
	}
	if err := agentdef.ValidateDefinitionSnapshot(s.Agent.Definition); err != nil {
		return fmt.Errorf("resolved_snapshot.agent.definition: %w", err)
	}
	if _, err := agentdef.ValidateAndNormalizeConfigSpec(s.Agent.Definition, s.Agent.Config); err != nil {
		return fmt.Errorf("resolved_snapshot.agent.config: %w", err)
	}
	if s.RunDefaults.PTY.Cols < 0 || s.RunDefaults.PTY.Rows < 0 {
		return fmt.Errorf("resolved_snapshot.run_defaults.pty cols/rows must be >= 0")
	}
	if len(s.Cases) == 0 {
		return fmt.Errorf("resolved_snapshot.cases must be non-empty")
	}
	for i, c := range s.Cases {
		if err := validateCase(c, s.Execution.Mode, executionTarget); err != nil {
			return fmt.Errorf("case[%d]: %w", i, err)
		}
	}
	if len(s.Instances) == 0 {
		return fmt.Errorf("resolved_snapshot.instances must be non-empty")
	}
	if err := validateInstances(s.Cases, s.Instances, s.Execution.SamplesPerCase); err != nil {
		return fmt.Errorf("resolved_snapshot.instances: %w", err)
	}
	return nil
}

func validateInstances(cases []Case, instances []InstanceSpec, samplesPerCase int) error {
	seenKeys := map[string]struct{}{}
	seenSamples := map[string]struct{}{}
	for i, inst := range instances {
		key := strings.TrimSpace(inst.InstanceKey)
		if key == "" {
			return fmt.Errorf("instance[%d].instance_key is required", i)
		}
		if _, ok := seenKeys[key]; ok {
			return fmt.Errorf("duplicate instance_key %q", key)
		}
		seenKeys[key] = struct{}{}
		if inst.CaseOrdinal < 0 || inst.CaseOrdinal >= len(cases) {
			return fmt.Errorf("instance[%d].case_ordinal %d out of range", i, inst.CaseOrdinal)
		}
		caseID := strings.TrimSpace(inst.CaseID)
		if caseID == "" {
			return fmt.Errorf("instance[%d].case_id is required", i)
		}
		if caseID != strings.TrimSpace(cases[inst.CaseOrdinal].CaseID) {
			return fmt.Errorf("instance[%d].case_id %q does not match case[%d].case_id %q", i, caseID, inst.CaseOrdinal, cases[inst.CaseOrdinal].CaseID)
		}
		if inst.SampleCount != samplesPerCase {
			return fmt.Errorf("instance[%d].sample_count must equal samples_per_case", i)
		}
		if inst.SampleIndex <= 0 || inst.SampleIndex > inst.SampleCount {
			return fmt.Errorf("instance[%d].sample_index must be between 1 and sample_count", i)
		}
		sampleKey := fmt.Sprintf("%s/%d", caseID, inst.SampleIndex)
		if _, ok := seenSamples[sampleKey]; ok {
			return fmt.Errorf("duplicate sample %s", sampleKey)
		}
		seenSamples[sampleKey] = struct{}{}
	}
	for _, c := range cases {
		caseID := strings.TrimSpace(c.CaseID)
		for sampleIndex := 1; sampleIndex <= samplesPerCase; sampleIndex++ {
			sampleKey := fmt.Sprintf("%s/%d", caseID, sampleIndex)
			if _, ok := seenSamples[sampleKey]; !ok {
				return fmt.Errorf("missing sample %s", sampleKey)
			}
		}
	}
	return nil
}

// ValidateCases checks prepared test inputs before any agent settings are selected.
func ValidateCases(cases []Case, executionMode ExecutionMode) error {
	if len(cases) == 0 {
		return fmt.Errorf("at least one case is required")
	}
	for i, c := range cases {
		if err := validateCase(c, executionMode, platform.TargetAuto); err != nil {
			return fmt.Errorf("case[%d] %q: %w", i, c.CaseID, err)
		}
	}
	return nil
}

func validateCase(c Case, executionMode ExecutionMode, executionTarget platform.Target) error {
	if strings.TrimSpace(c.CaseID) == "" {
		return fmt.Errorf("case_id is required")
	}
	hasImage := strings.TrimSpace(c.Image) != ""
	hasBuild := c.ImageBuild != nil
	if hasImage == hasBuild {
		return fmt.Errorf("case must set exactly one of image or image_build")
	}
	if hasImage && !IsPinnedImageRef(c.Image) {
		return fmt.Errorf("image must be pinned by digest (repo@sha256:... or sha256:...)")
	}
	if hasBuild {
		if err := validateCaseImageBuild(*c.ImageBuild); err != nil {
			return fmt.Errorf("image_build: %w", err)
		}
	}
	caseTarget, err := platform.ParseTarget(string(c.TargetPlatform))
	if err != nil {
		return fmt.Errorf("target_platform: %w", err)
	}
	if caseTarget != executionTarget && (c.PreparedImageID != "" || c.ResolvedImageDigest != "" || c.ImagePlatform != "") {
		return fmt.Errorf("target_platform %q does not match execution target %q", caseTarget, executionTarget)
	}
	hasPreparedID := strings.TrimSpace(c.PreparedImageID) != ""
	hasResolvedDigest := strings.TrimSpace(c.ResolvedImageDigest) != ""
	hasImagePlatform := c.ImagePlatform != ""
	if hasPreparedID || hasResolvedDigest || hasImagePlatform {
		if !hasPreparedID || !hasResolvedDigest || !hasImagePlatform {
			return fmt.Errorf("prepared_image_id, resolved_image_digest, and image_platform must be set together")
		}
		if !validLocalImageID(c.PreparedImageID) {
			return fmt.Errorf("prepared_image_id must be a sha256 image ID")
		}
		if !IsPinnedImageRef(c.ResolvedImageDigest) {
			return fmt.Errorf("resolved_image_digest must be pinned by sha256")
		}
		if _, err := platform.Parse(string(c.ImagePlatform)); err != nil {
			return fmt.Errorf("image_platform: %w", err)
		}
	}
	if strings.TrimSpace(c.InitialPrompt) == "" {
		return fmt.Errorf("initial_prompt is required")
	}
	if strings.TrimSpace(c.AgentCwd) == "" {
		return fmt.Errorf("agent_cwd is required")
	}
	if len(c.TestCommand) == 0 {
		return fmt.Errorf("test_command must be non-empty")
	}
	if strings.TrimSpace(c.TestCwd) == "" {
		return fmt.Errorf("test_cwd is required")
	}
	if c.TestTimeoutSecond <= 0 {
		return fmt.Errorf("test_timeout_seconds must be > 0")
	}
	if err := testassets.ValidateDescriptor(c.TestAssets, testassets.DefaultMaxArchiveBytes); err != nil {
		return fmt.Errorf("test_assets: %w", err)
	}
	if c.OracleAssets != nil {
		if err := validateCaseOracleAssets(*c.OracleAssets); err != nil {
			return fmt.Errorf("oracle_assets: %w", err)
		}
	}
	if c.Provenance != nil {
		if err := validateCaseProvenance(c, *c.Provenance); err != nil {
			return fmt.Errorf("provenance: %w", err)
		}
	}
	if executionMode == ExecutionModeOracleRun && c.OracleAssets == nil {
		return fmt.Errorf("oracle_assets are required in oracle_run mode")
	}
	return nil
}

func validLocalImageID(reference string) bool {
	trimmed := strings.TrimSpace(reference)
	if !strings.HasPrefix(trimmed, "sha256:") || len(trimmed) != len("sha256:")+64 {
		return false
	}
	return validSHA256(strings.TrimPrefix(trimmed, "sha256:"))
}

func validateCaseImageBuild(spec CaseImageBuild) error {
	if err := testassets.ValidateDescriptor(spec.Context, testassets.DefaultMaxArchiveBytes); err != nil {
		return fmt.Errorf("context: %w", err)
	}
	dockerfileRelPath := strings.TrimSpace(spec.DockerfileRelPath)
	if dockerfileRelPath == "" {
		return fmt.Errorf("dockerfile_rel_path is required")
	}
	if strings.Contains(dockerfileRelPath, "\\") {
		return fmt.Errorf("dockerfile_rel_path must use slash-separated relative paths")
	}
	normalized := path.Clean(dockerfileRelPath)
	if strings.HasPrefix(normalized, "/") {
		return fmt.Errorf("dockerfile_rel_path must be relative")
	}
	if normalized == "." || normalized == ".." || strings.HasPrefix(normalized, "../") {
		return fmt.Errorf("dockerfile_rel_path must not escape build context")
	}
	return nil
}

func validateCaseOracleAssets(spec OracleAssets) error {
	if err := testassets.ValidateDescriptor(spec, testassets.DefaultMaxArchiveBytes); err != nil {
		return err
	}
	hasSolveScript, err := testassets.ContainsPath(spec, "solve.sh", testassets.DefaultMaxArchiveBytes)
	if err != nil {
		return err
	}
	if !hasSolveScript {
		return fmt.Errorf("oracle assets must include solve.sh")
	}
	return nil
}
