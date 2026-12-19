package selections

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func validateSelectionLayout(selection Selection) error {
	for _, task := range selection.Tasks {
		casePath := task.Suite + "/cases/" + task.ID
		if task.CasePath != "" && task.CasePath != casePath {
			return &MaterializationError{Code: ErrMissingCase, Suite: task.Suite, CaseID: task.ID, Path: task.CasePath, Detail: "case_path must identify the selected suite case"}
		}
		promptPath := casePath + "/prompt.md"
		if task.PromptPath != "" && task.PromptPath != promptPath {
			return &MaterializationError{Code: ErrMissingCase, Suite: task.Suite, CaseID: task.ID, Path: task.PromptPath, Detail: "prompt_path must identify the selected case prompt"}
		}
		testPath := casePath + "/tests/test.sh"
		if task.TestEntrypoint != "" && task.TestEntrypoint != testPath {
			return &MaterializationError{Code: ErrMissingCase, Suite: task.Suite, CaseID: task.ID, Path: task.TestEntrypoint, Detail: "test_entrypoint must identify the selected case test script"}
		}
		for _, evidence := range task.EvidenceFiles {
			if evidence.Path != task.Suite && !strings.HasPrefix(evidence.Path, task.Suite+"/") {
				return &MaterializationError{Code: ErrUnsafeSourceTree, Suite: task.Suite, CaseID: task.ID, Path: evidence.Path, Detail: "evidence must remain inside its suite source tree"}
			}
		}
	}
	return nil
}

func selectedSuiteNames(selection Selection) []string {
	seen := make(map[string]struct{})
	names := make([]string, 0)
	for _, task := range selection.Tasks {
		if _, exists := seen[task.Suite]; exists {
			continue
		}
		seen[task.Suite] = struct{}{}
		names = append(names, task.Suite)
	}
	return names
}

func selectedCaseMap(selection Selection) map[string]map[string]struct{} {
	selected := make(map[string]map[string]struct{})
	for _, task := range selection.Tasks {
		cases := selected[task.Suite]
		if cases == nil {
			cases = make(map[string]struct{})
			selected[task.Suite] = cases
		}
		cases[task.ID] = struct{}{}
	}
	return selected
}

func validateSelectedSourceSuite(root, suite string, selectedCases map[string]struct{}) error {
	caseIDs := make([]string, 0, len(selectedCases))
	for caseID := range selectedCases {
		caseIDs = append(caseIDs, caseID)
	}
	sort.Strings(caseIDs)
	if err := requireSourceKind(filepath.Join(root, "suite.toml"), false); err != nil {
		return &MaterializationError{Code: ErrMissingSuite, Suite: suite, Path: suite + "/suite.toml", Detail: "selected suite must contain a regular suite.toml", Err: err}
	}
	if err := requireSourceKind(filepath.Join(root, "cases"), true); err != nil {
		if len(caseIDs) > 0 {
			caseID := caseIDs[0]
			return &MaterializationError{Code: ErrMissingCase, Suite: suite, CaseID: caseID, Path: suite + "/cases/" + caseID, Detail: "selected case directory is missing", Err: err}
		}
		return &MaterializationError{Code: ErrMissingSuite, Suite: suite, Path: suite + "/cases", Detail: "selected suite must contain a cases directory", Err: err}
	}
	for _, caseID := range caseIDs {
		caseRoot := filepath.Join(root, "cases", caseID)
		if err := requireSourceKind(caseRoot, true); err != nil {
			return &MaterializationError{Code: ErrMissingCase, Suite: suite, CaseID: caseID, Path: suite + "/cases/" + caseID, Detail: "selected case directory is missing", Err: err}
		}
		for _, required := range []string{"case.toml", "prompt.md", "tests/test.sh"} {
			if err := requireSourceKind(filepath.Join(caseRoot, filepath.FromSlash(required)), false); err != nil {
				return &MaterializationError{Code: ErrMissingCase, Suite: suite, CaseID: caseID, Path: suite + "/cases/" + caseID + "/" + required, Detail: "selected case file is missing", Err: err}
			}
		}
	}
	return nil
}

func requireSourceKind(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("source path is a symlink")
	}
	if directory && !info.IsDir() {
		return fmt.Errorf("source path is not a directory")
	}
	if !directory && !info.Mode().IsRegular() {
		return fmt.Errorf("source path is not a regular file")
	}
	return nil
}
