package compiler

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-core/testassets"
)

type SuiteInput struct {
	Path          string
	Git           *runbundle.SuiteGitRef
	Selection     *runbundle.SelectionLock
	SelectionRoot string
}

// PreparedSuites holds the immutable test inputs gathered while the user configures the agent.
type PreparedSuites struct {
	Name       string
	Cases      []runbundle.Case
	Sources    []runbundle.SuiteSource
	Selections []runbundle.SelectionLock
}

func PrepareSuites(inputs []SuiteInput, mode runbundle.ExecutionMode, progress CompileProgressFunc) (PreparedSuites, error) {
	return PrepareSuitesContext(context.Background(), inputs, mode, progress)
}

func PrepareSuitesContext(ctx context.Context, inputs []SuiteInput, mode runbundle.ExecutionMode, progress CompileProgressFunc) (PreparedSuites, error) {
	if err := ctx.Err(); err != nil {
		return PreparedSuites{}, err
	}
	if len(inputs) == 0 {
		return PreparedSuites{}, fmt.Errorf("at least one test suite is required")
	}
	selectionLocks, err := validateSelectionInputs(ctx, inputs)
	if err != nil {
		return PreparedSuites{}, err
	}
	type loadedSuite struct {
		doc    suiteFile
		cases  []runbundle.Case
		source runbundle.SuiteSource
		key    string
	}
	loaded := make([]loadedSuite, 0, len(inputs))
	names := make(map[string]int)
	seen := make(map[string]bool)
	for _, input := range inputs {
		if err := ctx.Err(); err != nil {
			return PreparedSuites{}, err
		}
		localPath, err := requireDir(input.Path, "suite")
		if err != nil {
			return PreparedSuites{}, err
		}
		identity, err := filepath.EvalSymlinks(localPath)
		if err != nil {
			return PreparedSuites{}, fmt.Errorf("resolve suite: %w", err)
		}
		if input.Git != nil {
			identity = input.Git.RepoURL + "//" + input.Git.Subdir
		}
		provenance, originalSuite, err := sourceProvenance(ctx, input, localPath)
		if err != nil {
			return PreparedSuites{}, err
		}
		if seen[identity] {
			return PreparedSuites{}, fmt.Errorf("the same test suite was selected more than once")
		}
		seen[identity] = true
		doc, cases, err := compileSuiteContext(ctx, localPath, normalizeExecutionMode(mode), progress)
		if err != nil {
			return PreparedSuites{}, err
		}
		if input.Selection != nil {
			if err := validateSelectedSuiteCases(*input.Selection, input.Git.Subdir, cases); err != nil {
				return PreparedSuites{}, err
			}
		}
		if mode != runbundle.ExecutionModeOracleRun {
			for i := range cases {
				if err := ctx.Err(); err != nil {
					return PreparedSuites{}, err
				}
				oracleDir := filepath.Join(localPath, "cases", cases[i].CaseID, "oracle")
				if _, err := os.Stat(filepath.Join(oracleDir, "solve.sh")); os.IsNotExist(err) {
					continue
				} else if err != nil {
					return PreparedSuites{}, err
				}
				assets, err := testassets.PackDirContext(ctx, oracleDir)
				if err != nil {
					return PreparedSuites{}, fmt.Errorf("package optional oracle: %w", err)
				}
				cases[i].OracleAssets = &assets
			}
		}
		name := strings.TrimSpace(doc.Name)
		if name == "" {
			name = filepath.Base(localPath)
		}
		doc.Name = name
		if originalSuite == "" {
			originalSuite = name
		}
		cases, err = attachCaseProvenance(cases, provenance, originalSuite)
		if err != nil {
			return PreparedSuites{}, err
		}
		names[name]++
		digest := sha256.Sum256([]byte(identity))
		key := fmt.Sprintf("%x", digest[:6])
		loaded = append(loaded, loadedSuite{doc: doc, cases: cases, key: key, source: runbundle.SuiteSource{Name: name, Path: localPath, Git: input.Git, Provenance: &provenance}})
	}
	result := PreparedSuites{Selections: selectionLocks}
	labels := make([]string, 0, len(loaded))
	for _, suite := range loaded {
		label := suite.doc.Name
		if names[label] > 1 {
			label += " [" + suite.key + "]"
		}
		suite.source.Name = label
		labels = append(labels, label)
		result.Sources = append(result.Sources, suite.source)
		for _, c := range suite.cases {
			c.OriginalCaseID = c.CaseID
			c.SuiteName = label
			if len(loaded) > 1 {
				c.CaseID = suite.key + "::" + c.CaseID
			}
			result.Cases = append(result.Cases, c)
		}
	}
	result.Name = strings.Join(labels, " + ")
	result.Selections, err = bindSelectionFingerprints(result.Selections, result.Cases)
	if err != nil {
		return PreparedSuites{}, err
	}
	if err := revalidateSelectionRoots(ctx, inputs); err != nil {
		return PreparedSuites{}, err
	}
	return result, nil
}
