package selections

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

func parseSets(root map[string]json.RawMessage) ([]SetSummary, error) {
	setsValue, err := requiredObject(root, "sets")
	if err != nil {
		return nil, err
	}
	if len(setsValue) == 0 {
		return nil, validationError(ErrMalformedManifest, "sets", "manifest must contain sets")
	}
	setNames := make([]string, 0, len(setsValue))
	for name := range setsValue {
		if !safeID(name) {
			return nil, validationError(ErrUnsafeID, "sets", fmt.Sprintf("unsafe set id %q", name))
		}
		setNames = append(setNames, name)
	}
	sort.Strings(setNames)
	sets := make([]SetSummary, 0, len(setNames))
	for _, name := range setNames {
		value, err := objectValue(setsValue, name)
		if err != nil {
			return nil, err
		}
		taskCount, err := requiredInt(value, "n_tasks")
		if err != nil {
			return nil, err
		}
		if taskCount < 0 {
			return nil, validationError(ErrMalformedManifest, "sets."+name+".n_tasks", "task count cannot be negative")
		}
		purpose, err := requiredString(value, "purpose")
		if err != nil {
			return nil, err
		}
		sets = append(sets, SetSummary{Name: name, Purpose: purpose, TaskCount: taskCount})
	}
	return sets, nil
}

func parseTasks(root map[string]json.RawMessage) ([]Task, error) {
	taskValues, err := requiredArray(root, "tasks")
	if err != nil {
		return nil, err
	}
	tasks := make([]Task, 0, len(taskValues))
	seenIDs := make(map[string]struct{}, len(taskValues))
	for index, raw := range taskValues {
		value, err := object(raw, fmt.Sprintf("tasks[%d]", index))
		if err != nil {
			return nil, err
		}
		id, err := requiredString(value, "id")
		if err != nil {
			return nil, err
		}
		if !safeID(id) {
			return nil, validationError(ErrUnsafeID, fmt.Sprintf("tasks[%d].id", index), fmt.Sprintf("unsafe task id %q", id))
		}
		suite, err := requiredString(value, "suite")
		if err != nil {
			return nil, err
		}
		identity := suiteIdentity(suite, id)
		if _, exists := seenIDs[identity]; exists {
			return nil, validationError(ErrDuplicateTask, "tasks", fmt.Sprintf("task %q in suite %q appears more than once", id, suite))
		}
		seenIDs[identity] = struct{}{}
		if !safeID(suite) {
			return nil, validationError(ErrUnsafeID, fmt.Sprintf("tasks[%d].suite", index), fmt.Sprintf("unsafe suite id %q", suite))
		}
		sets, err := requiredStringArray(value, "sets")
		if err != nil {
			return nil, err
		}
		seenSets := make(map[string]struct{}, len(sets))
		for _, setName := range sets {
			if !safeID(setName) {
				return nil, validationError(ErrUnsafeID, fmt.Sprintf("tasks[%d].sets", index), fmt.Sprintf("unsafe set id %q", setName))
			}
			if _, exists := seenSets[setName]; exists {
				return nil, validationError(ErrDuplicateSetAssignment, fmt.Sprintf("tasks[%d].sets", index), fmt.Sprintf("task %q repeats set %q", id, setName))
			}
			seenSets[setName] = struct{}{}
		}
		if len(sets) == 0 {
			return nil, validationError(ErrMalformedManifest, fmt.Sprintf("tasks[%d].sets", index), "task must belong to at least one set")
		}
		evidence, err := parseEvidenceFiles(value, index)
		if err != nil {
			return nil, err
		}
		task := Task{ID: id, Suite: suite, Sets: sets, EvidenceFiles: evidence}
		for key, target := range map[string]*string{"title": &task.Title, "capability": &task.Capability, "case_path": &task.CasePath, "prompt_path": &task.PromptPath, "test_entrypoint": &task.TestEntrypoint, "reviewed_test_or_metadata_path": &task.ReviewedTestOrMetadataPath} {
			value, err := optionalString(value, key)
			if err != nil {
				return nil, err
			}
			if strings.Contains(key, "path") || key == "test_entrypoint" {
				if value != "" && !safeRelativePath(value) {
					return nil, validationError(ErrUnsafePath, fmt.Sprintf("tasks[%d].%s", index, key), fmt.Sprintf("unsafe task path %q", value))
				}
			}
			*target = value
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func parseEvidenceFiles(value map[string]json.RawMessage, index int) ([]EvidenceFile, error) {
	entries, err := requiredArray(value, "evidence_files")
	if err != nil {
		return nil, err
	}
	evidence := make([]EvidenceFile, 0, len(entries))
	for fileIndex, raw := range entries {
		entry, err := object(raw, fmt.Sprintf("tasks[%d].evidence_files[%d]", index, fileIndex))
		if err != nil {
			return nil, err
		}
		filePath, err := requiredString(entry, "path")
		if err != nil {
			return nil, err
		}
		if !safeRelativePath(filePath) {
			return nil, validationError(ErrUnsafePath, fmt.Sprintf("tasks[%d].evidence_files[%d].path", index, fileIndex), fmt.Sprintf("unsafe evidence path %q", filePath))
		}
		hash, err := requiredString(entry, "git_blob_sha1")
		if err != nil {
			return nil, err
		}
		if !isHash40(hash) {
			return nil, validationError(ErrMalformedManifest, fmt.Sprintf("tasks[%d].evidence_files[%d].git_blob_sha1", index, fileIndex), "git_blob_sha1 must be a 40-character hexadecimal hash")
		}
		evidence = append(evidence, EvidenceFile{Path: filePath, GitBlobSHA1: hash})
	}
	return evidence, nil
}

func validateSetAssignments(sets []SetSummary, tasks []Task) error {
	declared := make(map[string]int, len(sets))
	for _, set := range sets {
		declared[set.Name] = set.TaskCount
	}
	actual := make(map[string]int, len(sets))
	for _, task := range tasks {
		for _, setName := range task.Sets {
			if _, exists := declared[setName]; !exists {
				return validationError(ErrUnknownSet, "tasks."+task.ID, fmt.Sprintf("task references unknown set %q", setName))
			}
			actual[setName]++
		}
	}
	for name, expected := range declared {
		if actual[name] != expected {
			return validationError(ErrSetCountMismatch, "sets."+name, fmt.Sprintf("declared %d tasks, found %d", expected, actual[name]))
		}
	}
	return nil
}

func safeID(value string) bool {
	if value == "" || len(value) > 128 || value[0] == '-' || value[0] == '.' {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}

func safeRelativePath(value string) bool {
	if value == "" || strings.ContainsRune(value, '\x00') || strings.ContainsRune(value, '\\') || path.IsAbs(value) {
		return false
	}
	clean := path.Clean(value)
	if clean != value || clean == "." {
		return false
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".." || part == "." || !safeID(part) {
			return false
		}
	}
	return true
}

func suiteIdentity(suite, id string) string {
	return suite + "\x00" + id
}

func isHash40(value string) bool {
	if len(value) != 40 {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F') || (char >= '0' && char <= '9') {
			continue
		}
		return false
	}
	return true
}

func safeRepository(value string) bool {
	parts := strings.Split(value, "/")
	return len(parts) == 2 && safeID(parts[0]) && safeID(parts[1])
}
