// Package configpaths resolves the shared Dawn application directory.
package configpaths

import (
	"os"
	"path/filepath"
	"strings"
)

func Home() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return FromUserHome(home)
}

func FromUserHome(userHome string) (string, error) {
	selected := strings.TrimSpace(os.Getenv("DAWN_HOME"))
	if selected == "" {
		return filepath.Join(userHome, ".dawn"), nil
	}
	if selected == "~" {
		selected = userHome
	} else if strings.HasPrefix(selected, "~/") {
		selected = filepath.Join(userHome, strings.TrimPrefix(selected, "~/"))
	}
	return filepath.Abs(selected)
}
