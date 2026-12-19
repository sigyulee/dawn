package localexecutor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type runtimeStorage struct{ Scratch, Volumes, Archives string }

func prepareRuntimeStorage(storage runtimeStorage) (runtimeStorage, error) {
	for _, field := range []*string{&storage.Scratch, &storage.Volumes, &storage.Archives} {
		value := strings.TrimSpace(*field)
		if value == "" {
			continue
		}
		if value == "~" || strings.HasPrefix(value, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return storage, err
			}
			if value == "~" {
				value = home
			} else {
				value = filepath.Join(home, strings.TrimPrefix(value, "~/"))
			}
		}
		absolute, err := filepath.Abs(value)
		if err != nil {
			return storage, err
		}
		if err := os.MkdirAll(absolute, 0o700); err != nil {
			return storage, fmt.Errorf("create selected runtime storage: %w", err)
		}
		*field = absolute
	}
	return storage, nil
}
