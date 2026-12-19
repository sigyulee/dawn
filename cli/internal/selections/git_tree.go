package selections

import (
	"context"
	slashpath "path"
	"sort"
	"strings"
)

type gitTreeEntry struct {
	mode     string
	kind     string
	objectID string
	path     string
}

type gitTreeRequest struct {
	repositoryRoot string
	revision       string
	selection      Selection
}

type gitTreeList struct {
	repositoryRoot string
	treeish        string
	path           string
	prefix         string
	recursive      bool
}

func listSelectedGitTree(ctx context.Context, request gitTreeRequest) ([]gitTreeEntry, error) {
	entries := make(map[string]gitTreeEntry)
	for _, suite := range selectedSuiteNames(request.selection) {
		topLevel, err := listGitTree(ctx, gitTreeList{repositoryRoot: request.repositoryRoot, treeish: request.revision + ":" + suite, prefix: suite})
		if err != nil {
			return nil, &MaterializationError{Code: ErrMissingSuite, Suite: suite, Path: suite, Detail: "read suite root from declared Git tree", Err: err}
		}
		for _, entry := range topLevel {
			if entry.path == suite+"/cases" {
				continue
			}
			if entry.kind == "blob" {
				entries[entry.path] = entry
				continue
			}
			if entry.kind != "tree" {
				return nil, &MaterializationError{Code: ErrUnsafeSourceTree, Path: entry.path, Detail: "unsupported Git object kind " + entry.kind}
			}
			common, err := listGitTree(ctx, gitTreeList{repositoryRoot: request.repositoryRoot, treeish: request.revision, path: entry.path, recursive: true})
			if err != nil {
				return nil, err
			}
			for _, item := range common {
				entries[item.path] = item
			}
		}
	}
	for _, task := range request.selection.Tasks {
		casePath := task.Suite + "/cases/" + task.ID
		selected, err := listGitTree(ctx, gitTreeList{repositoryRoot: request.repositoryRoot, treeish: request.revision, path: casePath, recursive: true})
		if err != nil {
			return nil, err
		}
		for _, item := range selected {
			entries[item.path] = item
		}
		for _, evidence := range task.EvidenceFiles {
			if _, exists := entries[evidence.Path]; exists {
				continue
			}
			listed, err := listGitTree(ctx, gitTreeList{repositoryRoot: request.repositoryRoot, treeish: request.revision, path: evidence.Path, recursive: true})
			if err != nil {
				return nil, err
			}
			for _, item := range listed {
				entries[item.path] = item
			}
		}
	}
	result := make([]gitTreeEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].path < result[j].path })
	return result, nil
}

func listGitTree(ctx context.Context, request gitTreeList) ([]gitTreeEntry, error) {
	args := []string{"ls-tree", "-z"}
	if request.recursive {
		args = append(args, "-r", "--full-tree")
	}
	args = append(args, request.treeish)
	if request.path != "" {
		args = append(args, "--", request.path)
	}
	output, err := gitOutputBytes(ctx, request.repositoryRoot, args...)
	if err != nil {
		return nil, &MaterializationError{Code: ErrRepositoryMismatch, Path: request.path, Detail: "read declared Git tree", Err: err}
	}
	entries := make([]gitTreeEntry, 0)
	for _, raw := range strings.Split(string(output), "\x00") {
		if raw == "" {
			continue
		}
		metadata, objectPath, ok := strings.Cut(raw, "\t")
		parts := strings.Fields(metadata)
		if request.prefix != "" {
			objectPath = request.prefix + "/" + objectPath
		}
		if !ok || len(parts) != 3 || slashpath.IsAbs(objectPath) || slashpath.Clean(objectPath) != objectPath || strings.ContainsAny(objectPath, "\\\x00\r\n") || len(parts[2]) != 40 {
			return nil, &MaterializationError{Code: ErrUnsafeSourceTree, Path: objectPath, Detail: "unsafe Git tree entry"}
		}
		entries = append(entries, gitTreeEntry{mode: parts[0], kind: parts[1], objectID: parts[2], path: objectPath})
	}
	return entries, nil
}
