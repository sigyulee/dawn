package app

import (
	"context"
	"fmt"
	"strings"

	"dawn.local/dawn/cli/internal/runhistory"
)

type compareOptions struct {
	format string
	paths  []string
}

func (a *App) runCompare(ctx context.Context, args []string) error {
	options, err := parseCompareArgs(args)
	if err != nil {
		return err
	}
	comparison, err := runhistory.Compare(ctx, options.paths)
	if err != nil {
		return err
	}
	switch options.format {
	case "json":
		return runhistory.WriteComparisonJSON(a.stdout, comparison)
	case "csv":
		return runhistory.WriteComparisonCSV(a.stdout, comparison)
	default:
		return fmt.Errorf("unsupported comparison format %q", options.format)
	}
}

func parseCompareArgs(args []string) (compareOptions, error) {
	options := compareOptions{format: "json", paths: []string{}}
	formatSeen := false
	flagsEnabled := true
	for index := 0; index < len(args); index++ {
		argument := args[index]
		if flagsEnabled && argument == "--" {
			flagsEnabled = false
			continue
		}
		if flagsEnabled && (argument == "--format" || strings.HasPrefix(argument, "--format=")) {
			if formatSeen {
				return compareOptions{}, fmt.Errorf("--format may be specified only once")
			}
			formatSeen = true
			if argument == "--format" {
				index++
				if index >= len(args) {
					return compareOptions{}, fmt.Errorf("--format requires json or csv")
				}
				options.format = strings.ToLower(strings.TrimSpace(args[index]))
			} else {
				options.format = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(argument, "--format=")))
			}
			continue
		}
		if flagsEnabled && strings.HasPrefix(argument, "-") {
			return compareOptions{}, fmt.Errorf("unknown compare flag %q", argument)
		}
		if argument == "" {
			return compareOptions{}, fmt.Errorf("comparison run path must not be empty")
		}
		options.paths = append(options.paths, argument)
	}
	if options.format != "json" && options.format != "csv" {
		return compareOptions{}, fmt.Errorf("--format must be json or csv, got %q", options.format)
	}
	if len(options.paths) < 2 {
		return compareOptions{}, fmt.Errorf("compare requires at least two run paths; the first is the baseline")
	}
	return options, nil
}
