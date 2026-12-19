package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"dawn.local/dawn/cli/internal/runhistory"
)

func (a *App) runHistory(ctx context.Context, args []string) error {
	flags := newFlagSet("history", a.stderr)
	root := flags.String("root", "", "Dawn runs root (default: saved setup output root)")
	jsonOutput := flags.Bool("json", false, "write deterministic JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected history argument %q", flags.Arg(0))
	}
	resolvedRoot := *root
	usingDefaultRoot := resolvedRoot == ""
	if usingDefaultRoot {
		var err error
		resolvedRoot, err = runhistory.DefaultRunsRoot()
		if err != nil {
			return fmt.Errorf("resolve history root: %w", err)
		}
	}
	history, err := runhistory.List(ctx, resolvedRoot)
	if err != nil {
		if !usingDefaultRoot || !errors.Is(err, os.ErrNotExist) {
			return err
		}
		absoluteRoot, pathErr := filepath.Abs(resolvedRoot)
		if pathErr != nil {
			return fmt.Errorf("resolve default history root: %w", pathErr)
		}
		history = runhistory.History{SchemaVersion: runhistory.ReportSchemaVersion, Root: absoluteRoot, Runs: []runhistory.Run{}, Errors: []runhistory.ReadFailure{}}
	}
	if *jsonOutput {
		return runhistory.WriteHistoryJSON(a.stdout, history)
	}
	return runhistory.WriteHistoryText(a.stdout, history)
}
