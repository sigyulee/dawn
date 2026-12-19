package runhistory

import (
	"os"
	"path/filepath"
	"strings"

	"dawn.local/dawn/runner/runner-core/store"
)

func safeArtifactReferences(runPath string, record store.AttemptRecord) []ArtifactReference {
	items := make([]ArtifactReference, 0, len(record.Artifacts))
	for _, artifact := range record.Artifacts {
		relative, ok := safeExistingArtifact(runPath, artifact.StoreKey)
		if !ok || strings.TrimSpace(artifact.Role) == "" || artifact.ByteSize < 0 {
			continue
		}
		sha := strings.TrimSpace(artifact.SHA256)
		if sha != "" && !validSHA256(sha) {
			continue
		}
		items = append(items, ArtifactReference{
			InstanceID: record.InstanceID,
			AttemptID:  record.AttemptID,
			Role:       strings.TrimSpace(artifact.Role),
			Path:       relative,
			SHA256:     sha,
			ByteSize:   artifact.ByteSize,
		})
	}
	return items
}

func safeExistingArtifact(runPath, raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "\\") {
		return "", false
	}
	native := filepath.FromSlash(trimmed)
	cleaned := filepath.Clean(native)
	if filepath.IsAbs(cleaned) || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return "", false
	}
	cursor := runPath
	parts := strings.Split(cleaned, string(os.PathSeparator))
	for index, part := range parts {
		if !safePathSegment(part) {
			return "", false
		}
		cursor = filepath.Join(cursor, part)
		info, err := os.Lstat(cursor)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", false
		}
		if index < len(parts)-1 && !info.IsDir() {
			return "", false
		}
		if index == len(parts)-1 && !info.Mode().IsRegular() {
			return "", false
		}
	}
	return filepath.ToSlash(cleaned), true
}
