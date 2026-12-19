package selections

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxManifestBytes int64 = 2 << 20

// Inspect validates a JSON or ZIP selection pack without materializing any files.
func Inspect(sourcePath string) (Inspection, error) {
	resolvedPath, err := resolveSourcePath(sourcePath)
	if err != nil {
		return Inspection{}, err
	}
	data, sourceKind, err := readManifest(sourcePath, resolvedPath)
	if err != nil {
		return Inspection{}, err
	}
	manifest, err := parseManifest(data)
	if err != nil {
		if validation, ok := err.(*ValidationError); ok {
			validation.RawPath = sourcePath
			validation.ResolvedPath = resolvedPath
		}
		return Inspection{}, err
	}
	return Inspection{Manifest: manifest, SourcePath: resolvedPath, SourceKind: sourceKind}, nil
}

// Load validates and returns a complete selection manifest.
func Load(sourcePath string) (Manifest, error) {
	inspection, err := Inspect(sourcePath)
	if err != nil {
		return Manifest{}, err
	}
	return inspection.Manifest, nil
}

func readManifest(rawPath, sourcePath string) ([]byte, SourceKind, error) {
	if strings.EqualFold(filepath.Ext(sourcePath), ".zip") {
		data, err := readZipManifest(rawPath, sourcePath)
		return data, SourceZIP, err
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		return nil, SourceJSON, pathValidationError(ErrInvalidSource, rawPath, sourcePath, fmt.Sprintf("stat source: %v", err))
	}
	if !info.Mode().IsRegular() {
		return nil, SourceJSON, pathValidationError(ErrInvalidSource, rawPath, sourcePath, "source is not a regular file")
	}
	if info.Size() > maxManifestBytes {
		return nil, SourceJSON, pathValidationError(ErrManifestTooLarge, rawPath, sourcePath, "JSON manifest exceeds size limit")
	}
	file, err := os.Open(sourcePath)
	if err != nil {
		return nil, SourceJSON, pathValidationError(ErrInvalidSource, rawPath, sourcePath, fmt.Sprintf("open source: %v", err))
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxManifestBytes+1))
	if err != nil {
		return nil, SourceJSON, pathValidationError(ErrInvalidSource, rawPath, sourcePath, fmt.Sprintf("read source: %v", err))
	}
	if int64(len(data)) > maxManifestBytes {
		return nil, SourceJSON, pathValidationError(ErrManifestTooLarge, rawPath, sourcePath, "JSON manifest exceeds size limit")
	}
	return data, SourceJSON, nil
}

func parseManifest(data []byte) (Manifest, error) {
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return Manifest{}, err
	}
	var root map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&root); err != nil {
		return Manifest{}, validationError(ErrMalformedManifest, "", fmt.Sprintf("decode JSON: %v", err))
	}
	if root == nil {
		return Manifest{}, validationError(ErrMalformedManifest, "", "manifest must be an object")
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return Manifest{}, validationError(ErrMalformedManifest, "", "manifest has trailing JSON")
		}
		return Manifest{}, validationError(ErrMalformedManifest, "", fmt.Sprintf("decode trailing JSON: %v", err))
	}

	schemaVersion, err := requiredInt(root, "schema_version")
	if err != nil {
		return Manifest{}, err
	}
	if schemaVersion != 1 {
		return Manifest{}, validationError(ErrUnknownSchema, "schema_version", fmt.Sprintf("schema %d is unsupported", schemaVersion))
	}
	name, err := optionalString(root, "name")
	if err != nil {
		return Manifest{}, err
	}
	sourceValue, err := requiredObject(root, "source")
	if err != nil {
		return Manifest{}, err
	}
	repository, err := requiredString(sourceValue, "repository")
	if err != nil {
		return Manifest{}, err
	}
	commit, err := requiredString(sourceValue, "commit")
	if err != nil {
		return Manifest{}, err
	}
	if !safeRepository(repository) || !isHash40(commit) {
		return Manifest{}, validationError(ErrMalformedManifest, "source", "repository must be an owner/repository slug and commit must be a 40-character hexadecimal hash")
	}
	sets, err := parseSets(root)
	if err != nil {
		return Manifest{}, err
	}
	tasks, err := parseTasks(root)
	if err != nil {
		return Manifest{}, err
	}
	if len(tasks) == 0 {
		return Manifest{}, validationError(ErrMalformedManifest, "tasks", "manifest must contain tasks")
	}
	if err := validateSetAssignments(sets, tasks); err != nil {
		return Manifest{}, err
	}
	return Manifest{SchemaVersion: schemaVersion, Name: name, Source: Source{Repository: repository, Commit: commit}, Sets: sets, Tasks: tasks}, nil
}

func resolveSourcePath(rawPath string) (string, error) {
	if IsURL(rawPath) {
		return "", pathValidationError(ErrInvalidSource, "", "", "a selection pack must be a local file")
	}
	if strings.TrimSpace(rawPath) == "" || strings.ContainsRune(rawPath, '\x00') {
		return "", pathValidationError(ErrInvalidSource, rawPath, "", "source path is empty or contains NUL")
	}
	resolved, err := filepath.Abs(rawPath)
	if err != nil {
		return "", pathValidationError(ErrInvalidSource, rawPath, "", fmt.Sprintf("resolve source path: %v", err))
	}
	return filepath.Clean(resolved), nil
}

func requiredObject(objectValue map[string]json.RawMessage, key string) (map[string]json.RawMessage, error) {
	raw, ok := objectValue[key]
	if !ok {
		return nil, validationError(ErrMalformedManifest, key, "required object is missing")
	}
	return object(raw, key)
}

func object(raw json.RawMessage, field string) (map[string]json.RawMessage, error) {
	var value map[string]json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return nil, validationError(ErrMalformedManifest, field, "expected object")
	}
	return value, nil
}

func requiredArray(objectValue map[string]json.RawMessage, key string) ([]json.RawMessage, error) {
	raw, ok := objectValue[key]
	if !ok {
		return nil, validationError(ErrMalformedManifest, key, "required array is missing")
	}
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, validationError(ErrMalformedManifest, key, "expected array")
	}
	return values, nil
}

func requiredString(objectValue map[string]json.RawMessage, key string) (string, error) {
	raw, ok := objectValue[key]
	if !ok {
		return "", validationError(ErrMalformedManifest, key, "required string is missing")
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", validationError(ErrMalformedManifest, key, "expected string")
	}
	return value, nil
}

func optionalString(objectValue map[string]json.RawMessage, key string) (string, error) {
	raw, ok := objectValue[key]
	if !ok {
		return "", nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", validationError(ErrMalformedManifest, key, "expected string")
	}
	return value, nil
}

func requiredInt(objectValue map[string]json.RawMessage, key string) (int, error) {
	raw, ok := objectValue[key]
	if !ok {
		return 0, validationError(ErrMalformedManifest, key, "required integer is missing")
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0, validationError(ErrMalformedManifest, key, "expected integer")
	}
	return value, nil
}

func requiredStringArray(objectValue map[string]json.RawMessage, key string) ([]string, error) {
	raw, ok := objectValue[key]
	if !ok {
		return nil, validationError(ErrMalformedManifest, key, "required string array is missing")
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, validationError(ErrMalformedManifest, key, "expected string array")
	}
	return values, nil
}

func objectValue(objectValue map[string]json.RawMessage, key string) (map[string]json.RawMessage, error) {
	raw, ok := objectValue[key]
	if !ok {
		return nil, validationError(ErrMalformedManifest, key, "object entry is missing")
	}
	return object(raw, key)
}
