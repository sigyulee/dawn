package selections

import "strings"

// SourcePathContext is the entered and normalized pack path from a selector.
type SourcePathContext struct {
	RawPath      string `json:"raw_path"`
	ResolvedPath string `json:"resolved_path"`
}

// IsURL distinguishes repository URLs from local paths and selection packs.
func IsURL(raw string) bool {
	value := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(value, "git::") || strings.HasPrefix(value, "git@") {
		return true
	}
	scheme, _, found := strings.Cut(value, "://")
	return found && !strings.ContainsAny(scheme, "/\\")
}

// IsSelectionSource reports whether raw uses the selection::<path>#<set> syntax.
func IsSelectionSource(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), sourcePrefix)
}

// NormalizeSource resolves only the pack path while preserving the selected set.
func NormalizeSource(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	rawPath, setName, err := parseSource(trimmed)
	if err != nil {
		return "", err
	}
	resolvedPath, err := resolveSourcePath(rawPath)
	if err != nil {
		return "", err
	}
	return sourcePrefix + resolvedPath + "#" + setName, nil
}

// ResolveSourcePath returns pack path context without reading the pack.
func ResolveSourcePath(raw string) (SourcePathContext, error) {
	rawPath, _, err := parseSource(strings.TrimSpace(raw))
	if err != nil {
		return SourcePathContext{}, err
	}
	resolvedPath, err := resolveSourcePath(rawPath)
	if err != nil {
		return SourcePathContext{}, err
	}
	return SourcePathContext{RawPath: rawPath, ResolvedPath: resolvedPath}, nil
}
