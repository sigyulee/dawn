package wizard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type pickerMode uint8

const (
	pickerFile pickerMode = iota + 1
	pickerDirectory
	pickerSuite
	pickerSelectionSet
	pickerDockerContext
)

type pickerEntry struct {
	name       string
	path       string
	directory  bool
	selectHere bool
	detail     string
}

type pickerState struct {
	open      bool
	loading   bool
	request   int
	field     string
	mode      pickerMode
	directory string
	entries   []pickerEntry
	selected  int
	err       string
	packPath  string
}

type pickerLoadedMsg struct {
	request   int
	field     string
	directory string
	entries   []pickerEntry
	err       error
}

type selectionPackLoadedMsg struct {
	request int
	field   string
	pack    SelectionPack
	err     error
}

func (m model) openPicker() (model, tea.Cmd) {
	id := m.fields()[m.focus]
	mode, ok := m.pickerMode(id)
	if !ok {
		m.message = "이 항목은 로컬 경로 선택을 지원하지 않습니다."
		return m, nil
	}
	m.editing = ""
	m.picker.request++
	m.picker.open, m.picker.loading = true, true
	m.picker.field, m.picker.mode = id, mode
	m.picker.entries, m.picker.selected, m.picker.err = nil, 0, ""
	m.syncFocus()
	if mode == pickerDockerContext {
		return m, loadDockerContextsCmd(m.ctx, m.picker.request, id, m.config.ListDockerContexts)
	}
	path, exact := m.effectiveInputValue(id)
	if mode == pickerSuite && isSelectionPath(path) {
		if raw, ok := selectionPackPath(path); ok {
			path, exact = raw, true
		} else {
			path, exact = "", false
		}
	}
	return m, loadPickerCmd(m.picker.request, id, mode, path, exact)
}

func (m model) pickerMode(id string) (pickerMode, bool) {
	switch {
	case id == "credential" && m.draft.AuthMode == AuthFile:
		return pickerFile, true
	case strings.HasPrefix(id, "suite"):
		return pickerSuite, true
	case id == "output" || id == "cache" || id == "scratch" || id == "archive" || id == "volume":
		return pickerDirectory, true
	case id == "docker":
		return pickerDockerContext, true
	default:
		return 0, false
	}
}

func selectionPackPath(source string) (string, bool) {
	const prefix = "selection::"
	if !strings.HasPrefix(source, prefix) {
		return "", false
	}
	body := strings.TrimPrefix(source, prefix)
	separator := strings.LastIndexByte(body, '#')
	if separator <= 0 {
		return "", false
	}
	return body[:separator], true
}

func loadPickerCmd(request int, field string, mode pickerMode, rawPath string, exact bool) tea.Cmd {
	return func() tea.Msg {
		directory, prefix, err := pickerLocation(rawPath, exact)
		if err != nil {
			return pickerLoadedMsg{request: request, field: field, err: err}
		}
		entries, err := readPickerEntries(directory, prefix, mode)
		return pickerLoadedMsg{request: request, field: field, directory: directory, entries: entries, err: err}
	}
}

func pickerLocation(rawPath string, exact bool) (directory, prefix string, err error) {
	path := rawPath
	if !exact {
		path = strings.TrimSpace(path)
	}
	if path == "" {
		path = "."
	}
	resolved, err := resolvePath(path, exact)
	if err != nil {
		return "", "", err
	}
	info, statErr := os.Stat(resolved)
	if statErr == nil {
		if info.IsDir() {
			return resolved, "", nil
		}
		return filepath.Dir(resolved), filepath.Base(resolved), nil
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return "", "", statErr
	}
	directory, prefix = filepath.Dir(resolved), filepath.Base(resolved)
	for {
		info, statErr = os.Stat(directory)
		if statErr == nil && info.IsDir() {
			return directory, prefix, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", "", statErr
		}
		prefix = filepath.Base(directory)
		directory = parent
	}
}

func readPickerEntries(directory, prefix string, mode pickerMode) ([]pickerEntry, error) {
	items, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	entries := make([]pickerEntry, 0, len(items)+1)
	if mode == pickerDirectory || mode == pickerSuite {
		entries = append(entries, pickerEntry{name: "현재 폴더 선택", path: directory, directory: true, selectHere: true})
	}
	for _, item := range items {
		if mode == pickerDirectory && !item.IsDir() {
			continue
		}
		if mode == pickerSuite && !item.IsDir() {
			extension := strings.ToLower(filepath.Ext(item.Name()))
			if !item.Type().IsRegular() || (extension != ".json" && extension != ".zip") {
				continue
			}
		}
		entries = append(entries, pickerEntry{name: item.Name(), path: filepath.Join(directory, item.Name()), directory: item.IsDir()})
	}
	sort.SliceStable(entries, func(left, right int) bool {
		if entries[left].selectHere != entries[right].selectHere {
			return entries[left].selectHere
		}
		if entries[left].directory != entries[right].directory {
			return entries[left].directory
		}
		return strings.ToLower(entries[left].name) < strings.ToLower(entries[right].name)
	})
	if prefix == "" {
		return entries, nil
	}
	filtered := make([]pickerEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.selectHere || strings.HasPrefix(strings.ToLower(entry.name), strings.ToLower(prefix)) {
			filtered = append(filtered, entry)
		}
	}
	if len(filtered) > 0 {
		return filtered, nil
	}
	return entries, nil
}

func loadDockerContextsCmd(ctx context.Context, request int, field string, list func(context.Context) ([]string, error)) tea.Cmd {
	return func() tea.Msg {
		if list == nil {
			return pickerLoadedMsg{request: request, field: field, err: errors.New("Docker 컨텍스트 목록을 읽는 기능을 사용할 수 없습니다")}
		}
		contexts, err := list(ctx)
		entries := make([]pickerEntry, 0, len(contexts))
		for _, name := range contexts {
			if name != "" {
				entries = append(entries, pickerEntry{name: name, path: name})
			}
		}
		return pickerLoadedMsg{request: request, field: field, entries: entries, err: err}
	}
}

func (m model) receivePicker(msg pickerLoadedMsg) (model, tea.Cmd) {
	if !m.picker.open || msg.request != m.picker.request || msg.field != m.picker.field {
		return m, nil
	}
	m.picker.loading = false
	m.picker.directory = msg.directory
	m.picker.entries = msg.entries
	m.picker.selected = 0
	if msg.err != nil {
		m.picker.err = safeText(msg.err.Error(), m.draft.AuthValue)
	} else {
		m.picker.err = ""
	}
	return m, nil
}

func (m model) inspectSelectionPack(path string) (model, tea.Cmd) {
	m.picker.request++
	m.picker.loading = true
	m.picker.entries, m.picker.err = nil, ""
	request, field, inspect := m.picker.request, m.picker.field, m.config.InspectSelection
	return m, func() tea.Msg {
		if inspect == nil {
			return selectionPackLoadedMsg{request: request, field: field, err: errors.New("선택 팩 검사 기능을 사용할 수 없습니다")}
		}
		pack, err := inspect(path)
		if pack.Path == "" {
			pack.Path = path
		}
		return selectionPackLoadedMsg{request: request, field: field, pack: pack, err: err}
	}
}

func (m model) receiveSelectionPack(msg selectionPackLoadedMsg) (model, tea.Cmd) {
	if !m.picker.open || msg.request != m.picker.request || msg.field != m.picker.field {
		return m, nil
	}
	m.picker.loading = false
	if msg.err != nil {
		m.picker.err = safeText(msg.err.Error(), m.draft.AuthValue)
		return m, nil
	}
	if len(msg.pack.Sets) == 0 {
		m.picker.err = "선택 팩에 사용할 수 있는 세트가 없습니다."
		return m, nil
	}
	m.picker.mode = pickerSelectionSet
	m.picker.packPath = msg.pack.Path
	m.picker.directory = msg.pack.Path
	m.picker.entries = make([]pickerEntry, 0, len(msg.pack.Sets))
	for _, set := range msg.pack.Sets {
		detail := fmt.Sprintf("%d개", set.TaskCount)
		if set.Purpose != "" {
			detail += " · " + set.Purpose
		}
		m.picker.entries = append(m.picker.entries, pickerEntry{
			name: set.Name, path: "selection::" + msg.pack.Path + "#" + set.Name, detail: detail,
		})
	}
	m.picker.selected = 0
	m.picker.err = ""
	return m, nil
}

func (m model) updatePicker(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+f":
		return m.openPickerDetail(), nil
	case "esc":
		if m.picker.mode == pickerSelectionSet {
			return m.returnToSelectionPacks()
		}
		m.picker.request++
		m.picker.open = false
		m.message = "경로 선택을 닫았습니다."
		return m, nil
	case "up", "down":
		if len(m.picker.entries) == 0 {
			return m, nil
		}
		delta := 1
		if msg.String() == "up" {
			delta = -1
		}
		m.picker.selected = (m.picker.selected + delta + len(m.picker.entries)) % len(m.picker.entries)
		return m, nil
	case "left":
		if m.picker.mode == pickerDockerContext {
			return m, nil
		}
		if m.picker.mode == pickerSelectionSet {
			return m.returnToSelectionPacks()
		}
		return m.loadPickerDirectory(filepath.Dir(m.picker.directory))
	case "enter":
		if m.picker.loading || len(m.picker.entries) == 0 {
			return m, nil
		}
		entry := m.picker.entries[m.picker.selected]
		if entry.directory && !entry.selectHere {
			return m.loadPickerDirectory(entry.path)
		}
		if m.picker.mode == pickerSuite && !entry.directory {
			return m.inspectSelectionPack(entry.path)
		}
		return m.choosePickerEntry(entry.path), nil
	default:
		return m, nil
	}
}

func (m model) returnToSelectionPacks() (model, tea.Cmd) {
	path := m.picker.packPath
	m.picker.mode = pickerSuite
	m.picker.packPath = ""
	if path == "" {
		path = m.picker.directory
	}
	return m.loadPickerDirectory(filepath.Dir(path))
}

func (m model) loadPickerDirectory(directory string) (model, tea.Cmd) {
	m.picker.request++
	m.picker.loading = true
	m.picker.entries, m.picker.err = nil, ""
	return m, loadPickerCmd(m.picker.request, m.picker.field, m.picker.mode, directory, true)
}

func (m model) choosePickerEntry(path string) model {
	id := m.picker.field
	before := m.inputValue(id)
	changed := before != path
	m.setCanonicalPath(id, path)
	m.picker.request++
	m.picker.open = false
	if changed {
		if isPreparationField(id) {
			m.invalidatePreparation("준비 설정이 변경되었습니다. 다시 준비하세요.")
		} else {
			m.cancelPendingPathCheck()
		}
	}
	delete(m.errors, id)
	m.focus = slicesIndex(m.fields(), id)
	m.syncFocus()
	return m
}
