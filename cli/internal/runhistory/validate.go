package runhistory

import (
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"

	"dawn.local/dawn/runner/runner-core/domain"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func validateRunRecords(records loadedRunRecords) error {
	bundle, manifest, results := records.Bundle, records.Manifest, records.Results
	runID := strings.TrimSpace(results.RunID)
	if runID == "" || manifest.RunID != runID {
		return fmt.Errorf("manifest and results run_id must be identical and non-empty")
	}
	if bundle.CreatedAt.IsZero() {
		return fmt.Errorf("bundle created_at is required")
	}
	if !knownRunState(manifest.State) || !knownRunState(results.State) || manifest.State != results.State {
		return fmt.Errorf("manifest/results run states are invalid or inconsistent")
	}
	if manifest.StartedAt != nil && manifest.EndedAt != nil && manifest.EndedAt.Before(*manifest.StartedAt) {
		return fmt.Errorf("run timestamps are reversed")
	}
	execution := bundle.ResolvedSnapshot.Execution
	if !knownExecutionMode(execution.Mode) || execution.SamplesPerCase <= 0 || execution.MaxConcurrency <= 0 || execution.RetryCount < 0 || execution.InstanceTimeoutSecond <= 0 {
		return fmt.Errorf("bundle execution parameters are invalid")
	}
	if _, err := platform.ParseTarget(string(execution.TargetPlatform)); err != nil {
		return fmt.Errorf("requested platform: %w", err)
	}
	requested := requestedConfiguration(bundle.ResolvedSnapshot.Agent)
	switch requested.ExecutionProfile {
	case "ordinary":
	case "clean":
		if !exactNumericVersion(requested.CLIVersion) {
			return fmt.Errorf("clean execution profile requires an exact requested CLI version")
		}
	default:
		return fmt.Errorf("unsupported execution profile %q", requested.ExecutionProfile)
	}
	if len(bundle.ResolvedSnapshot.Cases) > maxInstances || len(bundle.ResolvedSnapshot.Instances) > maxInstances || len(results.Instances) > maxInstances {
		return fmt.Errorf("run exceeds %d cases or instances", maxInstances)
	}
	if results.TotalCases != len(bundle.ResolvedSnapshot.Cases) || results.TotalInstances != len(results.Instances) || results.TotalInstances != len(bundle.ResolvedSnapshot.Instances) || results.SamplesPerCase != execution.SamplesPerCase {
		return fmt.Errorf("bundle and results denominators are inconsistent")
	}
	cases := make(map[string]runbundle.Case, len(bundle.ResolvedSnapshot.Cases))
	caseOrdinals := make(map[string]int, len(bundle.ResolvedSnapshot.Cases))
	for ordinal, item := range bundle.ResolvedSnapshot.Cases {
		if strings.TrimSpace(item.CaseID) == "" {
			return fmt.Errorf("bundle case_id is required")
		}
		if _, exists := cases[item.CaseID]; exists {
			return fmt.Errorf("duplicate case_id %q", item.CaseID)
		}
		if err := validateCaseProvenance(item); err != nil {
			return fmt.Errorf("case %q provenance: %w", item.CaseID, err)
		}
		cases[item.CaseID] = item
		caseOrdinals[item.CaseID] = ordinal
	}
	specs := make(map[string]runbundle.InstanceSpec, len(bundle.ResolvedSnapshot.Instances))
	samplesByCase := make(map[string]map[int]struct{}, len(cases))
	for _, spec := range bundle.ResolvedSnapshot.Instances {
		if strings.TrimSpace(spec.InstanceKey) == "" || spec.SampleIndex <= 0 || spec.SampleCount != execution.SamplesPerCase || spec.SampleIndex > spec.SampleCount {
			return fmt.Errorf("bundle instance specification is invalid")
		}
		expectedOrdinal, exists := caseOrdinals[spec.CaseID]
		if !exists {
			return fmt.Errorf("bundle instance references unknown case %q", spec.CaseID)
		}
		if spec.CaseOrdinal != expectedOrdinal {
			return fmt.Errorf("bundle instance case ordinal is invalid")
		}
		if _, exists := specs[spec.InstanceKey]; exists {
			return fmt.Errorf("duplicate instance_key %q", spec.InstanceKey)
		}
		specs[spec.InstanceKey] = spec
		if samplesByCase[spec.CaseID] == nil {
			samplesByCase[spec.CaseID] = make(map[int]struct{})
		}
		if _, exists := samplesByCase[spec.CaseID][spec.SampleIndex]; exists {
			return fmt.Errorf("duplicate sample %d for case %q", spec.SampleIndex, spec.CaseID)
		}
		samplesByCase[spec.CaseID][spec.SampleIndex] = struct{}{}
	}
	for caseID := range cases {
		if len(samplesByCase[caseID]) != execution.SamplesPerCase {
			return fmt.Errorf("case %q has %d scheduled samples; expected %d", caseID, len(samplesByCase[caseID]), execution.SamplesPerCase)
		}
	}
	instanceIDs := make(map[string]struct{}, len(results.Instances))
	caseByInstanceID := make(map[string]runbundle.Case, len(results.Instances))
	consumedSpecs := make(map[string]struct{}, len(specs))
	for _, instance := range results.Instances {
		if !knownInstanceState(instance.FinalState) || !safePathSegment(instance.InstanceID) {
			return fmt.Errorf("result instance state or identity is invalid")
		}
		if _, exists := instanceIDs[instance.InstanceID]; exists {
			return fmt.Errorf("duplicate instance_id %q", instance.InstanceID)
		}
		instanceIDs[instance.InstanceID] = struct{}{}
		spec, exists := specs[instance.InstanceKey]
		if !exists || spec.CaseID != instance.CaseID || spec.CaseOrdinal != instance.CaseOrdinal || spec.SampleIndex != instance.SampleIndex || spec.SampleCount != instance.SampleCount || instance.RuntimeMS < 0 {
			return fmt.Errorf("result instance %q does not match bundle specification", instance.InstanceID)
		}
		if _, exists := consumedSpecs[instance.InstanceKey]; exists {
			return fmt.Errorf("bundle instance specification %q is consumed more than once", instance.InstanceKey)
		}
		consumedSpecs[instance.InstanceKey] = struct{}{}
		caseByInstanceID[instance.InstanceID] = cases[instance.CaseID]
	}
	if len(consumedSpecs) != len(specs) {
		return fmt.Errorf("results consume %d of %d bundle instance specifications", len(consumedSpecs), len(specs))
	}
	for _, attempt := range records.Attempts {
		if attempt.RunID != runID {
			return fmt.Errorf("attempt %q belongs to another run", attempt.AttemptID)
		}
		if _, exists := instanceIDs[attempt.InstanceID]; !exists {
			return fmt.Errorf("attempt %q belongs to unknown instance", attempt.AttemptID)
		}
		bundleCase := caseByInstanceID[attempt.InstanceID]
		effectivePlatform := bundleCase.ImagePlatform
		if bundleCase.Provenance != nil && bundleCase.Provenance.Protocol.ImagePlatform != "" {
			effectivePlatform = bundleCase.Provenance.Protocol.ImagePlatform
		}
		if effectivePlatform != "" && attempt.ResolvedContainerPlatform != "" && string(effectivePlatform) != string(attempt.ResolvedContainerPlatform) {
			return fmt.Errorf("attempt %q actual platform %q conflicts with effective protocol %q", attempt.AttemptID, attempt.ResolvedContainerPlatform, effectivePlatform)
		}
	}
	return nil
}

func validateCaseProvenance(item runbundle.Case) error {
	provenance := item.Provenance
	if provenance == nil {
		return nil
	}
	if !validSHA256(provenance.TaskContentFingerprintSHA256) || !validSHA256(provenance.ProtocolFingerprintSHA256) {
		return fmt.Errorf("task and protocol fingerprints must be lowercase SHA-256")
	}
	if provenance.Protocol.ImagePlatform != "" {
		if _, err := platform.Parse(string(provenance.Protocol.ImagePlatform)); err != nil {
			return err
		}
	}
	expected, err := runbundle.NewCaseProvenance(runbundle.CaseProvenanceInput{
		Case: item, Source: provenance.Source, OriginalSuite: provenance.OriginalSuite,
		OriginalCaseID: provenance.OriginalCaseID, AdapterVersion: provenance.AdapterVersion,
		OracleSHA256: provenance.OracleSHA256,
	})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(expected, *provenance) {
		return fmt.Errorf("provenance hashes or fingerprints do not match bundled case content")
	}
	return nil
}

func validSHA256(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func knownExecutionMode(mode runbundle.ExecutionMode) bool {
	switch mode {
	case runbundle.ExecutionModeFull, runbundle.ExecutionModeDryRun, runbundle.ExecutionModeOracleRun:
		return true
	default:
		return false
	}
}

func knownRunState(state domain.RunState) bool {
	switch state {
	case domain.RunStateQueued, domain.RunStateRunning, domain.RunStateCanceling, domain.RunStateCompleted, domain.RunStateFailed, domain.RunStateCanceled:
		return true
	default:
		return false
	}
}

func knownInstanceState(state domain.InstanceState) bool {
	switch state {
	case domain.InstanceStatePending, domain.InstanceStateProvisioning, domain.InstanceStateImageBuilding, domain.InstanceStateAgentServerInstalling, domain.InstanceStateBooting, domain.InstanceStateAgentInstalling, domain.InstanceStateAgentConfiguring, domain.InstanceStateAgentRunning, domain.InstanceStateAgentCollecting, domain.InstanceStateOracleApplying, domain.InstanceStateTesting, domain.InstanceStateCollecting, domain.InstanceStateSucceeded, domain.InstanceStateTestFailed, domain.InstanceStateInfraFailed, domain.InstanceStateCanceled:
		return true
	default:
		return false
	}
}
