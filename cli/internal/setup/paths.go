package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawn.local/dawn/cli/internal/remotesuite"
	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
)

func expandPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			path = home
		} else {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return filepath.Abs(path)
}

func (s *Session) normalizeBasics(basics wizard.Basics) (wizard.Basics, error) {
	if strings.TrimSpace(basics.Name) == "" {
		return basics, fmt.Errorf("run name is required")
	}
	if basics.Concurrency < 1 || basics.Concurrency > wizard.MaxConcurrentAgents {
		return basics, fmt.Errorf("concurrent agents must be between 1 and %d", wizard.MaxConcurrentAgents)
	}
	if len(basics.Suites) == 0 {
		return basics, fmt.Errorf("at least one test suite is required")
	}
	normalized, _, err := s.normalizeStoragePaths(basics)
	if err != nil {
		return basics, err
	}
	if normalized.AuthMode == wizard.AuthFile {
		normalized.AuthValue, err = expandPath(normalized.AuthValue)
		if err != nil {
			return basics, fmt.Errorf("resolve auth.json path: %w", err)
		}
	}
	normalized.Suites = make([]string, 0, len(basics.Suites))
	for _, source := range basics.Suites {
		protocolSource := strings.TrimSpace(source)
		if selections.IsSelectionSource(protocolSource) {
			value, err := selections.NormalizeSource(protocolSource)
			if err != nil {
				return basics, err
			}
			normalized.Suites = append(normalized.Suites, value)
			continue
		}
		if remotesuite.IsRemoteSuite(protocolSource) {
			normalized.Suites = append(normalized.Suites, protocolSource)
			continue
		}
		value, err := expandPath(source)
		if err != nil {
			return basics, fmt.Errorf("resolve local suite path: %w", err)
		}
		normalized.Suites = append(normalized.Suites, value)
	}
	return normalized, nil
}

func (s *Session) normalizeStoragePaths(basics wizard.Basics) (wizard.Basics, []StoragePath, error) {
	raw := basics
	fields := []struct {
		role     StorageRole
		path     *string
		rawPath  string
		fallback string
	}{
		{StorageOutput, &basics.OutputRoot, raw.OutputRoot, filepath.Join(s.config.Home, "runs")},
		{StorageCache, &basics.CacheRoot, raw.CacheRoot, filepath.Join(s.config.Home, "cache", "suites")},
		{StorageScratch, &basics.ScratchRoot, raw.ScratchRoot, filepath.Join(s.config.Home, "tmp")},
		{StorageArchive, &basics.ImageArchiveDir, raw.ImageArchiveDir, ""},
		{StorageVolume, &basics.VolumeRoot, raw.VolumeRoot, ""},
	}
	paths := make([]StoragePath, 0, len(fields))
	for _, field := range fields {
		if strings.TrimSpace(*field.path) == "" {
			*field.path = field.fallback
		}
		resolved, err := expandPath(*field.path)
		if err != nil {
			return raw, nil, fmt.Errorf("resolve %s storage path: %w", field.role, err)
		}
		*field.path = resolved
		if resolved != "" {
			paths = append(paths, StoragePath{Role: field.role, RawPath: field.rawPath, ResolvedPath: resolved})
		}
	}
	return basics, paths, nil
}

// InspectStorage normalizes and inspects configured storage without writing it.
func (s *Session) InspectStorage(basics wizard.Basics) (StorageInspection, error) {
	_, paths, err := s.normalizeStoragePaths(basics)
	if err != nil {
		return StorageInspection{}, err
	}
	inspection := StorageInspection{Paths: paths}
	for _, storage := range paths {
		info, err := os.Stat(storage.ResolvedPath)
		if errors.Is(err, os.ErrNotExist) {
			inspection.Missing = append(inspection.Missing, storage)
			continue
		}
		if err != nil {
			return StorageInspection{}, storagePathError(storage, pathIssue{recovery: RecoveryRetry, detail: "inspect selected storage directory", err: err})
		}
		if !info.IsDir() {
			return StorageInspection{}, storagePathError(storage, pathIssue{recovery: RecoveryChangePath, detail: "selected storage path is not a directory"})
		}
	}
	return inspection, nil
}

func createStorage(raw, normalized wizard.Basics, roles ...StorageRole) error {
	allowed := make(map[StorageRole]struct{}, len(roles))
	for _, role := range roles {
		allowed[role] = struct{}{}
	}
	fields := []StoragePath{
		{Role: StorageOutput, RawPath: raw.OutputRoot, ResolvedPath: normalized.OutputRoot},
		{Role: StorageCache, RawPath: raw.CacheRoot, ResolvedPath: normalized.CacheRoot},
		{Role: StorageScratch, RawPath: raw.ScratchRoot, ResolvedPath: normalized.ScratchRoot},
		{Role: StorageArchive, RawPath: raw.ImageArchiveDir, ResolvedPath: normalized.ImageArchiveDir},
		{Role: StorageVolume, RawPath: raw.VolumeRoot, ResolvedPath: normalized.VolumeRoot},
	}
	for _, storage := range fields {
		if storage.ResolvedPath == "" {
			continue
		}
		if len(allowed) > 0 {
			if _, exists := allowed[storage.Role]; !exists {
				continue
			}
		}
		info, err := os.Stat(storage.ResolvedPath)
		if err == nil {
			if !info.IsDir() {
				return storagePathError(storage, pathIssue{recovery: RecoveryChangePath, detail: "selected storage path is not a directory"})
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return storagePathError(storage, pathIssue{recovery: RecoveryRetry, detail: "inspect selected storage directory", err: err})
		}
		if err := os.MkdirAll(storage.ResolvedPath, 0o700); err != nil {
			return storagePathError(storage, pathIssue{recovery: RecoveryRetry, detail: "create selected storage directory", err: err})
		}
	}
	return nil
}

type pathIssue struct {
	recovery RecoveryKind
	detail   string
	err      error
}

func storagePathError(storage StoragePath, issue pathIssue) error {
	return &PathError{Resource: resourceForStorage(storage.Role), RawPath: storage.RawPath, ResolvedPath: storage.ResolvedPath, SuggestedRecovery: issue.recovery, Detail: issue.detail, Err: issue.err}
}

func resourceForStorage(role StorageRole) ResourceKind {
	switch role {
	case StorageOutput:
		return ResourceOutput
	case StorageCache:
		return ResourceCache
	case StorageScratch:
		return ResourceScratch
	case StorageArchive:
		return ResourceArchive
	case StorageVolume:
		return ResourceVolume
	default:
		return ResourceKind(role)
	}
}
