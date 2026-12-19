package runhistory

import (
	"errors"
	"os"
	"path/filepath"
)

type recentSettings struct {
	Draft struct {
		OutputRoot string
	}
}

func DefaultRunsRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	fallback := filepath.Join(home, ".dawn", "runs")
	path := filepath.Join(home, ".dawn", "recent.json")
	var settings recentSettings
	if err := readJSONFile(path, maxPreparationBytes, &settings); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fallback, nil
		}
		return "", err
	}
	configured := settings.Draft.OutputRoot
	if configured == "" {
		return fallback, nil
	}
	return filepath.Abs(configured)
}
