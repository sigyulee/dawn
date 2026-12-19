package configpaths

import (
	"path/filepath"
	"testing"
)

func TestSelectedDawnHomeWinsWithoutChangingUserHome(t *testing.T) {
	selected := filepath.Join(t.TempDir(), "selected")
	t.Setenv("DAWN_HOME", selected)
	got, err := FromUserHome("/different-user-home")
	if err != nil || got != selected {
		t.Fatalf("selected home ignored: %s %v", got, err)
	}
}

func TestDawnHomeExpandsTildeAgainstUserHome(t *testing.T) {
	t.Setenv("DAWN_HOME", "~/data/dawn")
	got, err := FromUserHome("/user-home")
	if err != nil || got != "/user-home/data/dawn" {
		t.Fatalf("home not expanded: %s %v", got, err)
	}
}
