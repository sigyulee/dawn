package compiler

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"dawn.local/dawn/cli/internal/sourcehash"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

const suiteAdapterVersion = "dawn-test-suite-v1"

func validateSelectionInputs(ctx context.Context, inputs []SuiteInput) ([]runbundle.SelectionLock, error) {
	seenCases := make(map[string]struct{})
	seenLocks := make(map[string]string)
	locks := make([]runbundle.SelectionLock, 0)
	for index, input := range inputs {
		if input.Selection == nil {
			continue
		}
		if err := runbundle.ValidateSelectionLock(*input.Selection); err != nil {
			return nil, fmt.Errorf("suite input %d selection: %w", index, err)
		}
		if input.Git == nil {
			return nil, fmt.Errorf("suite input %d selection requires exact git source metadata", index)
		}
		if input.Selection.Source.RepositoryURL != input.Git.RepoURL || input.Selection.Source.Revision != input.Git.ResolvedCommit {
			return nil, fmt.Errorf("suite input %d selection source does not match resolved git source", index)
		}
		if strings.TrimSpace(input.SelectionRoot) == "" {
			return nil, fmt.Errorf("suite input %d selection root is required", index)
		}
		selectionRoot, err := filepath.Abs(input.SelectionRoot)
		if err != nil {
			return nil, fmt.Errorf("suite input %d selection root: %w", index, err)
		}
		suitePath, err := filepath.Abs(input.Path)
		if err != nil {
			return nil, fmt.Errorf("suite input %d path: %w", index, err)
		}
		expectedSuitePath := filepath.Join(selectionRoot, "suites", filepath.FromSlash(input.Git.Subdir))
		if filepath.Clean(suitePath) != filepath.Clean(expectedSuitePath) {
			return nil, fmt.Errorf("suite input %d path is outside its selection root", index)
		}
		matched := 0
		for _, selected := range input.Selection.Cases {
			if selected.Suite != input.Git.Subdir {
				continue
			}
			matched++
			key := provenanceCaseKey(input.Selection.Source, selected.Suite, selected.CaseID)
			if _, exists := seenCases[key]; exists {
				return nil, fmt.Errorf("duplicate selected case %q in suite %q", selected.CaseID, selected.Suite)
			}
			seenCases[key] = struct{}{}
		}
		if matched == 0 {
			return nil, fmt.Errorf("selection contains no cases for resolved suite %q", input.Git.Subdir)
		}
		lockKey := input.Selection.Source.RepositoryURL + "\x00" + input.Selection.Source.Revision + "\x00" + input.Selection.ManifestSHA256 + "\x00" + input.Selection.SetName
		if previousRoot, exists := seenLocks[lockKey]; exists && previousRoot != selectionRoot {
			return nil, fmt.Errorf("selection lock was supplied from multiple materialization roots")
		} else if !exists {
			if err := validateSelectionRoot(ctx, selectionRoot, *input.Selection); err != nil {
				return nil, err
			}
			locks = append(locks, *input.Selection)
			seenLocks[lockKey] = selectionRoot
		}
	}
	return locks, nil
}

func validateSelectionRoot(ctx context.Context, root string, lock runbundle.SelectionLock) error {
	selectedDigest, err := sourcehash.Tree(ctx, filepath.Join(root, "suites"))
	if err != nil {
		return fmt.Errorf("hash materialized selected content: %w", err)
	}
	if selectedDigest != lock.SelectedContentSHA256 {
		return fmt.Errorf("materialized selected content hash does not match selection lock")
	}
	for _, selected := range lock.Cases {
		casePath := filepath.Join(root, "suites", filepath.FromSlash(selected.Suite), "cases", selected.CaseID)
		caseDigest, err := sourcehash.Tree(ctx, casePath)
		if err != nil {
			return fmt.Errorf("hash materialized case %s/%s: %w", selected.Suite, selected.CaseID, err)
		}
		if caseDigest != selected.ContentSHA256 {
			return fmt.Errorf("materialized case %s/%s content hash does not match selection lock", selected.Suite, selected.CaseID)
		}
	}
	return nil
}

func revalidateSelectionRoots(ctx context.Context, inputs []SuiteInput) error {
	seen := make(map[string]struct{})
	for _, input := range inputs {
		if input.Selection == nil {
			continue
		}
		key := input.Selection.Source.RepositoryURL + "\x00" + input.Selection.Source.Revision + "\x00" + input.Selection.ManifestSHA256 + "\x00" + input.Selection.SetName
		if _, exists := seen[key]; exists {
			continue
		}
		if err := validateSelectionRoot(ctx, input.SelectionRoot, *input.Selection); err != nil {
			return err
		}
		seen[key] = struct{}{}
	}
	return nil
}

func provenanceCaseKey(source runbundle.SourceProvenance, suite, caseID string) string {
	return string(source.Kind) + "\x00" + source.RepositoryURL + "\x00" + source.Revision + "\x00" + source.ContentSHA256 + "\x00" + suite + "\x00" + caseID
}

func sourceProvenance(ctx context.Context, input SuiteInput, localPath string) (runbundle.SourceProvenance, string, error) {
	if input.Selection != nil {
		return input.Selection.Source, input.Git.Subdir, nil
	}
	if input.Git != nil {
		originalSuite := strings.TrimSpace(input.Git.Subdir)
		return runbundle.SourceProvenance{Kind: runbundle.SourceProvenanceGit, RepositoryURL: input.Git.RepoURL, Revision: input.Git.ResolvedCommit}, originalSuite, nil
	}
	digest, err := sourcehash.Tree(ctx, localPath)
	if err != nil {
		return runbundle.SourceProvenance{}, "", fmt.Errorf("hash local suite content: %w", err)
	}
	return runbundle.SourceProvenance{Kind: runbundle.SourceProvenanceLocal, ContentSHA256: digest}, "", nil
}

func attachCaseProvenance(cases []runbundle.Case, source runbundle.SourceProvenance, originalSuite string) ([]runbundle.Case, error) {
	result := append([]runbundle.Case(nil), cases...)
	for index := range result {
		caseID := strings.TrimSpace(result[index].CaseID)
		oracleHash := ""
		if result[index].OracleAssets != nil {
			oracleHash = result[index].OracleAssets.ArchiveTGZSHA256
		}
		provenance, err := runbundle.NewCaseProvenance(runbundle.CaseProvenanceInput{
			Case: result[index], Source: source, OriginalSuite: originalSuite,
			OriginalCaseID: caseID, AdapterVersion: suiteAdapterVersion, OracleSHA256: oracleHash,
		})
		if err != nil {
			return nil, fmt.Errorf("case %q provenance: %w", caseID, err)
		}
		result[index].Provenance = &provenance
	}
	return result, nil
}

func validateSelectedSuiteCases(lock runbundle.SelectionLock, subdir string, cases []runbundle.Case) error {
	want := make(map[string]struct{})
	for _, selected := range lock.Cases {
		if selected.Suite == subdir {
			want[selected.CaseID] = struct{}{}
		}
	}
	if len(want) != len(cases) {
		return fmt.Errorf("selected suite %q compiled %d cases, lock requires %d", subdir, len(cases), len(want))
	}
	for _, testCase := range cases {
		if _, exists := want[testCase.CaseID]; !exists {
			return fmt.Errorf("suite %q compiled unselected case %q", subdir, testCase.CaseID)
		}
	}
	return nil
}

func bindSelectionFingerprints(locks []runbundle.SelectionLock, cases []runbundle.Case) ([]runbundle.SelectionLock, error) {
	byIdentity := make(map[string]runbundle.CaseProvenance, len(cases))
	for _, testCase := range cases {
		if testCase.Provenance == nil {
			continue
		}
		key := provenanceCaseKey(testCase.Provenance.Source, testCase.Provenance.OriginalSuite, testCase.Provenance.OriginalCaseID)
		byIdentity[key] = *testCase.Provenance
	}
	result := append([]runbundle.SelectionLock(nil), locks...)
	for lockIndex := range result {
		result[lockIndex].Cases = append([]runbundle.SelectionCase(nil), result[lockIndex].Cases...)
		for caseIndex := range result[lockIndex].Cases {
			selected := &result[lockIndex].Cases[caseIndex]
			key := provenanceCaseKey(result[lockIndex].Source, selected.Suite, selected.CaseID)
			provenance, exists := byIdentity[key]
			if !exists {
				return nil, fmt.Errorf("selection case %q in suite %q has no compiled provenance", selected.CaseID, selected.Suite)
			}
			selected.TaskContentFingerprintSHA256 = provenance.TaskContentFingerprintSHA256
			selected.ProtocolFingerprintSHA256 = provenance.ProtocolFingerprintSHA256
		}
	}
	return result, nil
}

// RebindSelectionFingerprints returns cloned locks bound to current case protocols.
func RebindSelectionFingerprints(locks []runbundle.SelectionLock, cases []runbundle.Case) ([]runbundle.SelectionLock, error) {
	rebound, err := bindSelectionFingerprints(locks, cases)
	if err != nil {
		return nil, err
	}
	for lockIndex := range locks {
		for caseIndex := range locks[lockIndex].Cases {
			original := locks[lockIndex].Cases[caseIndex].TaskContentFingerprintSHA256
			if original != "" && rebound[lockIndex].Cases[caseIndex].TaskContentFingerprintSHA256 != original {
				return nil, fmt.Errorf("selection case %q in suite %q changed task content during protocol rebind", locks[lockIndex].Cases[caseIndex].CaseID, locks[lockIndex].Cases[caseIndex].Suite)
			}
			if original != "" {
				rebound[lockIndex].Cases[caseIndex].TaskContentFingerprintSHA256 = original
			}
		}
	}
	return rebound, nil
}
