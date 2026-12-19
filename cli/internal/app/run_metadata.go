package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawn.local/dawn/cli/internal/setup"
)

const (
	executionPreflightSchema = "dawn.execution-preflight/v1"
	preparationSchema        = "dawn.preparation/v1"
)

type executionPreflightRecord struct {
	SchemaVersion       string `json:"schema_version"`
	ExecutionProfile    string `json:"execution_profile"`
	RequestedCLIVersion string `json:"requested_cli_version"`
	CustomBindInventory string `json:"custom_bind_inventory"`
	CustomBindCount     int    `json:"custom_bind_count"`
}

type preparationRecord struct {
	SchemaVersion string `json:"schema_version"`
	SourceMS      *int64 `json:"source_milliseconds"`
	ImageMS       *int64 `json:"image_milliseconds"`
}

type runMetadata struct {
	Execution   executionPreflightRecord
	Preparation *setup.PreparationTimings
}

func executionProfile(request localRunRequest) string {
	value, _ := request.Submit.Bundle.ResolvedSnapshot.Agent.Config.Input["execution_profile"].(string)
	profile := strings.TrimSpace(value)
	if profile == "" {
		return "ordinary"
	}
	return profile
}

func requestedCLIVersion(request localRunRequest) string {
	value, _ := request.Submit.Bundle.ResolvedSnapshot.Agent.Config.Input["codex_version"].(string)
	return strings.TrimSpace(value)
}

func validateExecutionPreflight(request localRunRequest) error {
	if executionProfile(request) != "clean" {
		return nil
	}
	if !request.CustomBindInventoryKnown {
		return fmt.Errorf("clean execution profile cannot start because custom agent bind inventory was not observed")
	}
	if count := len(request.Executor.Binds); count != 0 {
		return fmt.Errorf("clean execution profile requires zero custom agent binds; observed %d", count)
	}
	return nil
}

func metadataForRequest(request localRunRequest) runMetadata {
	status := "unknown"
	if request.CustomBindInventoryKnown {
		status = "observed"
	}
	return runMetadata{
		Execution: executionPreflightRecord{
			SchemaVersion:       executionPreflightSchema,
			ExecutionProfile:    executionProfile(request),
			RequestedCLIVersion: requestedCLIVersion(request),
			CustomBindInventory: status,
			CustomBindCount:     len(request.Executor.Binds),
		},
		Preparation: request.PreparationTimings,
	}
}

// writeRunMetadata records current-run controls after submission has created
// the output directory and before the service starts any execution work.
func writeRunMetadata(outputDir string, metadata runMetadata) error {
	internalDir := filepath.Join(outputDir, "internal")
	if err := os.MkdirAll(internalDir, 0o700); err != nil {
		return fmt.Errorf("create run metadata directory: %w", err)
	}
	if err := writeJSONAtomic(filepath.Join(internalDir, "execution-preflight.json"), metadata.Execution); err != nil {
		return fmt.Errorf("write execution preflight: %w", err)
	}
	if metadata.Preparation == nil {
		return nil
	}
	if negativeDuration(metadata.Preparation.SourceMilliseconds) || negativeDuration(metadata.Preparation.ImageMilliseconds) {
		return fmt.Errorf("write preparation timing: duration must be nonnegative")
	}
	record := preparationRecord{
		SchemaVersion: preparationSchema,
		SourceMS:      cloneInt64(metadata.Preparation.SourceMilliseconds),
		ImageMS:       cloneInt64(metadata.Preparation.ImageMilliseconds),
	}
	if err := writeJSONAtomic(filepath.Join(internalDir, "preparation.json"), record); err != nil {
		return fmt.Errorf("write preparation timing: %w", err)
	}
	return nil
}

func writeRunMetadataWhenMaterialized(outputDir string, metadata runMetadata) error {
	info, err := os.Stat(outputDir)
	if os.IsNotExist(err) {
		// Some in-memory Service implementations intentionally have no local
		// run directory. The production local service creates it in SubmitRun.
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect submitted run output: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("submitted run output %q is not a directory", outputDir)
	}
	return writeRunMetadata(outputDir, metadata)
}

func writeJSONAtomic(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".metadata-*.json")
	if err != nil {
		return err
	}
	temporaryPath := file.Name()
	defer func() {
		_ = file.Close()
		_ = os.Remove(temporaryPath)
	}()
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	if _, err := file.Write(body); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return err
	}
	return nil
}

func cloneInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func negativeDuration(value *int64) bool { return value != nil && *value < 0 }
