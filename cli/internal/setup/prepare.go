package setup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func (s *Session) Prepare(ctx context.Context, basics wizard.Basics, emit func(wizard.Progress)) (wizard.Prepared, error) {
	s.mu.Lock()
	s.generation++
	generation := s.generation
	s.prepared = make(map[string]preparation)
	s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return wizard.Prepared{}, err
	}
	rawBasics := basics
	basics, err := s.normalizeBasics(basics)
	if err != nil {
		return wizard.Prepared{}, err
	}
	report := progressReporter(emit, basics.AuthValue)
	report("Authentication", "Checking selected credentials")
	auth, err := resolveAuthWithRaw(basics, rawBasics.AuthValue)
	if err != nil {
		return wizard.Prepared{}, err
	}
	if err := createStorage(rawBasics, basics); err != nil {
		return wizard.Prepared{}, err
	}
	sourceStarted := s.config.Now()
	inputs, paths, err := s.resolveSuiteInputs(ctx, sourceResolution{raw: rawBasics, normalized: basics, report: report})
	if err != nil {
		return wizard.Prepared{}, err
	}
	suites, err := compiler.PrepareSuitesContext(ctx, inputs, runbundle.ExecutionModeFull, func(progress compiler.CompileProgress) {
		if ctx.Err() == nil {
			report("Validation", fmt.Sprintf("%s · %d/%d cases", progress.Message, progress.CompletedCases, progress.TotalCases))
		}
	})
	if err != nil {
		return wizard.Prepared{}, err
	}
	if err := ctx.Err(); err != nil {
		return wizard.Prepared{}, err
	}
	if err := runbundle.ValidateCases(suites.Cases, runbundle.ExecutionModeFull); err != nil {
		return wizard.Prepared{}, fmt.Errorf("validate prepared cases: %w", err)
	}
	sourceMilliseconds := elapsedMilliseconds(sourceStarted, s.config.Now())
	imageStarted := s.config.Now()
	report("Docker", "Checking selected daemon")
	if err := s.probeDocker(ctx, basics, report); err != nil {
		return wizard.Prepared{}, err
	}
	imageResult, err := s.prepareImages(ctx, localexecutor.ImagePrepareConfig{
		DockerBinary: s.config.DockerBinary, DockerContext: basics.DockerContext, ScratchRoot: basics.ScratchRoot,
		ArchiveDir: basics.ImageArchiveDir, MaxConcurrency: min(basics.Concurrency, 2), TargetPlatform: basics.TargetPlatform,
	}, suites.Cases, func(progress localexecutor.ImageProgress) {
		parts := []string{progress.Stage}
		if progress.CaseID != "" {
			parts = append(parts, progress.CaseID)
		}
		if progress.Message != "" {
			parts = append(parts, progress.Message)
		}
		report("Images", strings.Join(parts, " · "))
	})
	if err != nil {
		return wizard.Prepared{}, fmt.Errorf("prepare Docker images: %w", err)
	}
	cases := imageResult.Cases
	if err := rebindCaseProvenance(cases); err != nil {
		return wizard.Prepared{}, fmt.Errorf("bind prepared image provenance: %w", err)
	}
	suites.Selections, err = compiler.RebindSelectionFingerprints(suites.Selections, cases)
	if err != nil {
		return wizard.Prepared{}, fmt.Errorf("bind prepared selection protocols: %w", err)
	}
	if err := validateImagePreparation(imageResult, runbundle.ExecutionModeFull, basics.TargetPlatform); err != nil {
		return wizard.Prepared{}, fmt.Errorf("validate image-prepared cases: %w", err)
	}
	imageMilliseconds := elapsedMilliseconds(imageStarted, s.config.Now())
	suites.Cases = cases
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return wizard.Prepared{}, fmt.Errorf("create preparation ID: %w", err)
	}
	id := hex.EncodeToString(random[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return wizard.Prepared{}, err
	}
	if generation != s.generation {
		return wizard.Prepared{}, fmt.Errorf("preparation was superseded by a newer setup")
	}
	s.prepared = map[string]preparation{id: {
		key:     wizard.PreparationKey(basics),
		suites:  cloneSuites(suites),
		auth:    auth,
		timings: PreparationTimings{SourceMilliseconds: &sourceMilliseconds, ImageMilliseconds: &imageMilliseconds},
	}}
	policy := imageResult.Platform
	return wizard.Prepared{ID: id, SuitePaths: paths, CaseCount: len(cases), Summary: suites.Name, Platform: &policy}, nil
}

func validateImagePreparation(result localexecutor.ImagePreparationResult, mode runbundle.ExecutionMode, requested platform.Target) error {
	target, err := platform.ParseTarget(string(requested))
	if err != nil {
		return fmt.Errorf("target platform: %w", err)
	}
	if result.Platform.Requested != "" {
		policyTarget, err := platform.ParseTarget(string(result.Platform.Requested))
		if err != nil {
			return fmt.Errorf("prepared platform target: %w", err)
		}
		if policyTarget != target {
			return fmt.Errorf("prepared platform target %q does not match requested target %q", policyTarget, target)
		}
	}

	validationCases := append([]runbundle.Case(nil), result.Cases...)
	for index := range validationCases {
		caseTarget, err := platform.ParseTarget(string(validationCases[index].TargetPlatform))
		if err != nil {
			return fmt.Errorf("case[%d] %q target platform: %w", index, validationCases[index].CaseID, err)
		}
		hasPreparedImage := validationCases[index].PreparedImageID != "" || validationCases[index].ResolvedImageDigest != "" || validationCases[index].ImagePlatform != ""
		if hasPreparedImage && caseTarget != target {
			return fmt.Errorf("case[%d] %q target platform %q does not match requested target %q", index, validationCases[index].CaseID, caseTarget, target)
		}

		// ValidateCases is the pre-agent validation API and therefore compares
		// against auto. The setup boundary has checked the requested target above;
		// this copy retains the effective image platform while validating the
		// remaining prepared-image and case invariants.
		validationCases[index].TargetPlatform = platform.TargetAuto
	}
	if err := rebindCaseProvenance(validationCases); err != nil {
		return fmt.Errorf("bind validation provenance: %w", err)
	}
	return runbundle.ValidateCases(validationCases, mode)
}

func (s *Session) prepareImages(ctx context.Context, cfg localexecutor.ImagePrepareConfig, cases []runbundle.Case, emit func(localexecutor.ImageProgress)) (localexecutor.ImagePreparationResult, error) {
	if s.config.PrepareImages != nil {
		prepared, err := s.config.PrepareImages(ctx, cfg, cases, emit)
		return localexecutor.ImagePreparationResult{Cases: prepared}, err
	}
	return s.config.PrepareImagesWithPolicy(ctx, cfg, cases, emit)
}

func cloneSuites(suites compiler.PreparedSuites) compiler.PreparedSuites {
	suites.Cases = append([]runbundle.Case(nil), suites.Cases...)
	suites.Sources = append([]runbundle.SuiteSource(nil), suites.Sources...)
	suites.Selections = append([]runbundle.SelectionLock(nil), suites.Selections...)
	for i := range suites.Cases {
		c := &suites.Cases[i]
		c.TestCommand = append([]string(nil), c.TestCommand...)
		if c.ImageBuild != nil {
			build := *c.ImageBuild
			c.ImageBuild = &build
		}
		if c.OracleAssets != nil {
			oracle := *c.OracleAssets
			c.OracleAssets = &oracle
		}
		if c.Provenance != nil {
			provenance := *c.Provenance
			provenance.Protocol.TestCommand = append([]string(nil), provenance.Protocol.TestCommand...)
			c.Provenance = &provenance
		}
	}
	for i := range suites.Sources {
		if suites.Sources[i].Git != nil {
			git := *suites.Sources[i].Git
			suites.Sources[i].Git = &git
		}
		if suites.Sources[i].Provenance != nil {
			provenance := *suites.Sources[i].Provenance
			suites.Sources[i].Provenance = &provenance
		}
	}
	for index := range suites.Selections {
		suites.Selections[index].Cases = append([]runbundle.SelectionCase(nil), suites.Selections[index].Cases...)
	}
	return suites
}

func rebindCaseProvenance(cases []runbundle.Case) error {
	for index := range cases {
		if cases[index].Provenance == nil {
			continue
		}
		previous := cases[index].Provenance
		provenance, err := runbundle.NewCaseProvenance(runbundle.CaseProvenanceInput{
			Case: cases[index], Source: previous.Source, OriginalSuite: previous.OriginalSuite,
			OriginalCaseID: previous.OriginalCaseID, AdapterVersion: previous.AdapterVersion, OracleSHA256: previous.OracleSHA256,
		})
		if err != nil {
			return err
		}
		cases[index].Provenance = &provenance
	}
	return nil
}
