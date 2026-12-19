package selections

import (
	"fmt"
	"strings"
)

const sourcePrefix = "selection::"

// Select resolves a raw selection::<path>#<set> source into typed metadata.
func Select(rawSource string) (Selection, error) {
	rawPath, setName, err := parseSource(rawSource)
	if err != nil {
		return Selection{}, err
	}
	inspection, err := Inspect(rawPath)
	if err != nil {
		return Selection{}, err
	}
	var selectedSet SetSummary
	found := false
	for _, candidate := range inspection.Manifest.Sets {
		if candidate.Name == setName {
			selectedSet = candidate
			found = true
			break
		}
	}
	if !found {
		return Selection{}, pathValidationError(ErrUnknownSet, rawPath, inspection.SourcePath, fmt.Sprintf("set %q is not declared", setName))
	}
	tasks := make([]Task, 0, selectedSet.TaskCount)
	for _, task := range inspection.Manifest.Tasks {
		for _, taskSet := range task.Sets {
			if taskSet == setName {
				tasks = append(tasks, task)
				break
			}
		}
	}
	return Selection{Manifest: inspection.Manifest, Set: selectedSet, Tasks: tasks, RawSource: rawSource, ResolvedPath: inspection.SourcePath, SourceKind: inspection.SourceKind}, nil
}

func parseSource(rawSource string) (string, string, error) {
	if !strings.HasPrefix(rawSource, sourcePrefix) {
		return "", "", validationError(ErrInvalidSource, "source", "expected selection::<path>#<set>")
	}
	body := strings.TrimPrefix(rawSource, sourcePrefix)
	separator := strings.LastIndexByte(body, '#')
	if separator <= 0 || separator == len(body)-1 {
		return "", "", validationError(ErrInvalidSource, "source", "expected one non-empty path and set")
	}
	rawPath, setName := body[:separator], body[separator+1:]
	if !safeID(setName) {
		return "", "", validationError(ErrUnsafeID, "source.set", fmt.Sprintf("unsafe set id %q", setName))
	}
	return rawPath, setName, nil
}
