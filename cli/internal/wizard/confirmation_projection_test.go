package wizard

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func Test_MissingStorageConfirmation_projects_hostile_path_before_layout_and_detail(t *testing.T) {
	for _, width := range []int{80, 120} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			// Given
			m, rawPath, visiblePath, activeSequence := missingHostileCacheConfirmation(t)
			m.width, m.height = width, 100

			// When
			layout := m.formLayout()
			pathRow := -1
			for index, row := range layout.rows {
				if row.kind == rowNotice && row.path {
					pathRow = index
					break
				}
			}
			if pathRow < 0 {
				t.Fatal("missing storage path has no confirmation row")
			}
			main := m.View().Content
			next, _ := m.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
			m = requireModel(t, next)
			detail := m.View().Content

			// Then
			projectedLines := make([]string, len(layout.lines[pathRow]))
			for index, line := range layout.lines[pathRow] {
				projectedLines[index] = ansi.Strip(line)
			}
			if got := strings.Join(projectedLines, ""); got != visiblePath {
				t.Fatalf("confirmation geometry used raw terminal controls at %d columns: got=%q want=%q", width, got, visiblePath)
			}
			if got, want := layout.rowHeight(pathRow), len(wrapPath(visiblePath, m.formWidth())); got != want {
				t.Fatalf("confirmation row height used different bytes at %d columns: got=%d want=%d", width, got, want)
			}
			assertInertConfirmationPath(t, "main", main, rawPath, activeSequence)
			assertInertConfirmationPath(t, "detail", detail, rawPath, activeSequence)
		})
	}
}

func Test_MissingStorageConfirmation_affirmative_creates_exact_raw_hostile_path(t *testing.T) {
	// Given
	m, rawPath, visiblePath, _ := missingHostileCacheConfirmation(t)
	if _, err := os.Stat(rawPath); !os.IsNotExist(err) {
		t.Fatalf("raw target changed before consent: %v", err)
	}

	// When
	next, create := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	if create == nil {
		t.Fatal("affirmative confirmation did not return an asynchronous create command")
	}
	next, _ = m.Update(create())
	m = requireModel(t, next)
	if m.cancelPreparation != nil {
		defer m.cancelPreparation()
	}

	// Then
	if _, err := os.Stat(rawPath); err != nil {
		t.Fatalf("affirmative confirmation did not create the exact raw target: %v", err)
	}
	if _, err := os.Stat(visiblePath); !os.IsNotExist(err) {
		t.Fatalf("display projection was created instead of the raw target: %v", err)
	}
}

func Test_MissingStorageConfirmation_cancel_never_creates_raw_hostile_path(t *testing.T) {
	// Given
	m, rawPath, _, _ := missingHostileCacheConfirmation(t)

	// When
	next, command := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = requireModel(t, next)

	// Then
	if command != nil || m.confirmation != nil {
		t.Fatal("Escape did not close missing-storage confirmation synchronously")
	}
	if _, err := os.Stat(rawPath); !os.IsNotExist(err) {
		t.Fatalf("cancel created or changed the raw target: %v", err)
	}
	if got := m.values()["cache"]; got != rawPath {
		t.Fatalf("cancel changed the raw form value: got_bytes=%d want_bytes=%d", len(got), len(rawPath))
	}
}

func missingHostileCacheConfirmation(t *testing.T) (model, string, string, string) {
	t.Helper()
	root := t.TempDir()
	activeSequence := string([]byte{0x1b}) + "]52;c;confirmation-payload" + string([]byte{0x07})
	rawPath := filepath.Join(root, "missing-"+activeSequence+"-tab\tline\n-target-tail")
	visiblePath := filepath.Join(root, "missing-␛]52;c;confirmation-payload␇-tab␉line␊-target-tail")
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{
		Name: "run", AuthMode: CodexToken, AuthValue: "synthetic-secret",
		Suites: []string{"https://example.invalid/suite"}, Concurrency: 1, CacheRoot: rawPath,
	}}})
	m, check := m.beginPreparation()
	if check == nil {
		t.Fatal("missing hostile cache did not reach real path preflight")
	}
	next, follow := m.Update(check())
	m = requireModel(t, next)
	if follow != nil || m.confirmation == nil || len(m.confirmation.missing) != 1 {
		t.Fatal("real path preflight did not stop at one missing-storage confirmation")
	}
	if got := m.confirmation.missing[0].path; got != rawPath {
		t.Fatalf("preflight changed raw creation identity: got_bytes=%d want_bytes=%d", len(got), len(rawPath))
	}
	return m, rawPath, visiblePath, activeSequence
}

func assertInertConfirmationPath(t *testing.T, surface, content, rawPath, activeSequence string) {
	t.Helper()
	if strings.Contains(content, rawPath) || strings.Contains(content, activeSequence) || strings.ContainsRune(content, '\x07') {
		t.Fatalf("active filesystem control reached confirmation %s", surface)
	}
	visible := ansi.Strip(content)
	for _, marker := range []string{"␛", "␇", "␉", "␊", "target-tail"} {
		if !strings.Contains(visible, marker) {
			t.Fatalf("confirmation %s omitted visible path marker %q", surface, marker)
		}
	}
}
