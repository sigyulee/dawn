package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

type savedDefaults struct {
	Draft        wizard.Draft `json:"draft"`
	AuthFilePath string       `json:"auth_file_path,omitempty"`
}

func New(config Config) (*Session, error) {
	userHome, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	if config.Home == "" {
		config.Home = filepath.Join(userHome, ".dawn")
	}
	config.Home, err = expandPath(config.Home)
	if err != nil {
		return nil, fmt.Errorf("resolve Dawn home: %w", err)
	}
	if config.DefinitionPath != "" {
		config.DefinitionPath, err = expandPath(config.DefinitionPath)
		if err != nil {
			return nil, fmt.Errorf("resolve Codex definition: %w", err)
		}
	}
	if config.DockerBinary == "" {
		config.DockerBinary = "docker"
	}
	if config.PrepareImages == nil && config.PrepareImagesWithPolicy == nil {
		config.PrepareImagesWithPolicy = localexecutor.PrepareImagesWithPolicy
	}
	if config.MaterializeSelection == nil {
		config.MaterializeSelection = selections.Materialize
	}
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	s := &Session{config: config, prepared: make(map[string]preparation)}
	s.defaults = wizard.Draft{
		Basics: wizard.Basics{Name: "evaluation", AuthMode: wizard.AuthFile, AuthValue: filepath.Join(userHome, ".codex", "auth.json"), Concurrency: 4,
			OutputRoot: filepath.Join(config.Home, "runs"), CacheRoot: filepath.Join(config.Home, "cache", "suites"), ScratchRoot: filepath.Join(config.Home, "tmp"), VolumeRoot: filepath.Join(config.Home, "cache", "volumes"), TargetPlatform: platform.TargetAuto},
		Model: "gpt-5.4", Effort: "xhigh", Samples: 1, TimeoutSeconds: 1800, RetryCount: 1, ExecutionMode: "full", ExecutionProfile: "ordinary", CodexVersion: "latest",
	}
	body, err := os.ReadFile(filepath.Join(config.Home, "recent.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read recent Dawn settings: %w", err)
	}
	var saved savedDefaults
	if err := json.Unmarshal(body, &saved); err != nil {
		return nil, fmt.Errorf("recent Dawn settings contain invalid JSON")
	}
	s.defaults = saved.Draft
	applyNewDefaults(&s.defaults)
	s.defaults.AuthValue = ""
	if saved.Draft.AuthMode == wizard.AuthFile {
		s.defaults.AuthValue = saved.AuthFilePath
	}
	return s, nil
}

func applyNewDefaults(draft *wizard.Draft) {
	if draft.TargetPlatform == "" {
		draft.TargetPlatform = platform.TargetAuto
	}
	if draft.ExecutionProfile == "" {
		draft.ExecutionProfile = "ordinary"
	}
	if draft.CodexVersion == "" {
		draft.CodexVersion = "latest"
	}
}

func (s *Session) Defaults() wizard.Draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	draft := s.defaults
	draft.Suites = append([]string(nil), draft.Suites...)
	return draft
}

func (s *Session) SaveDefaults(draft wizard.Draft) error {
	draft.Suites = append([]string(nil), draft.Suites...)
	saved := savedDefaults{Draft: draft}
	if draft.AuthMode == wizard.AuthFile {
		saved.AuthFilePath = draft.AuthValue
	}
	saved.Draft.AuthValue = ""
	body, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return fmt.Errorf("encode recent Dawn settings: %w", err)
	}
	if err := os.MkdirAll(s.config.Home, 0700); err != nil {
		return fmt.Errorf("create Dawn settings directory: %w", err)
	}
	file, err := os.CreateTemp(s.config.Home, ".recent-*.json")
	if err != nil {
		return fmt.Errorf("stage recent Dawn settings: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if _, err := file.Write(body); err != nil {
		file.Close()
		return fmt.Errorf("write recent Dawn settings: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync recent Dawn settings: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close recent Dawn settings: %w", err)
	}
	if err := os.Rename(path, filepath.Join(s.config.Home, "recent.json")); err != nil {
		return fmt.Errorf("save recent Dawn settings: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.defaults = saved.Draft
	if draft.AuthMode == wizard.AuthFile {
		s.defaults.AuthValue = saved.AuthFilePath
	}
	return nil
}
