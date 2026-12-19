package wizard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type pathCheckIntent uint8

const (
	pathCheckPrepare pathCheckIntent = iota + 1
	pathCheckStart
)

type missingDirectory struct {
	field string
	path  string
	exact bool
}

type pathCheckMsg struct {
	id      int
	intent  pathCheckIntent
	errors  map[string]string
	missing []missingDirectory
}

type confirmationState struct {
	id       int
	intent   pathCheckIntent
	missing  []missingDirectory
	selected int
	creating bool
	err      string
}

type directoriesCreatedMsg struct {
	id     int
	intent pathCheckIntent
	err    error
}

func (m model) beginPathCheck(intent pathCheckIntent) (model, tea.Cmd) {
	if m.cancelPathCheck != nil {
		m.cancelPathCheck()
	}
	m.pathCheckID++
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelPathCheck = cancel
	m.checkingPaths = true
	m.confirmation = nil
	m.message = "로컬 경로를 확인하고 있습니다."
	id, basics := m.pathCheckID, m.draft.Basics
	inspectStorage := m.config.InspectStorage
	exactPaths := make(map[string]bool)
	for _, field := range []string{"credential", "output", "cache", "scratch", "archive", "volume"} {
		_, exactPaths[field] = m.effectiveInputValue(field)
	}
	suitePaths := make([]missingDirectory, 0, len(m.suiteIDs))
	for _, field := range m.suiteIDs {
		path, exact := m.effectiveInputValue(field)
		if !exact {
			path = strings.TrimSpace(path)
		}
		if path != "" {
			suitePaths = append(suitePaths, missingDirectory{field: field, path: path, exact: exact})
		}
	}
	return m, func() tea.Msg {
		return checkLocalPaths(ctx, id, intent, basics, suitePaths, exactPaths, inspectStorage)
	}
}

func checkLocalPaths(ctx context.Context, id int, intent pathCheckIntent, basics Basics, suitePaths []missingDirectory, exactPaths map[string]bool, inspectStorage func(Basics) (StorageInspection, error)) pathCheckMsg {
	result := pathCheckMsg{id: id, intent: intent, errors: make(map[string]string)}
	if !beforePathCheck(ctx) {
		return result
	}
	if basics.AuthMode == AuthFile {
		checkRequiredFile(ctx, "credential", basics.AuthValue, exactPaths["credential"], result.errors)
	}
	for _, suite := range suitePaths {
		if isRemoteSource(suite.path) {
			continue
		}
		checkRequiredDirectory(ctx, suite.field, suite.path, suite.exact, "모음 경로", result.errors)
	}
	if inspectStorage != nil {
		inspection, err := inspectStorage(basics)
		if err != nil {
			applyPathCheckError(&result, err, basics, suitePaths)
			return result
		}
		for _, storage := range inspection.Missing {
			field := storage.Field
			if field == "" {
				continue
			}
			path := storage.ResolvedPath
			if path == "" {
				result.errors[field] = "저장 폴더의 해석된 경로가 없습니다. 경로를 수정하세요."
				continue
			}
			result.missing = append(result.missing, missingDirectory{field: field, path: path, exact: true})
		}
		return result
	}
	directories := []missingDirectory{
		{field: "output", path: basics.OutputRoot, exact: exactPaths["output"]},
		{field: "cache", path: basics.CacheRoot, exact: exactPaths["cache"]},
		{field: "scratch", path: basics.ScratchRoot, exact: exactPaths["scratch"]},
		{field: "archive", path: basics.ImageArchiveDir, exact: exactPaths["archive"]},
		{field: "volume", path: basics.VolumeRoot, exact: exactPaths["volume"]},
	}
	for _, directory := range directories {
		if strings.TrimSpace(directory.path) == "" || ctx.Err() != nil {
			continue
		}
		resolved, err := resolvePath(directory.path, directory.exact)
		if err != nil {
			result.errors[directory.field] = safeText("경로를 확인할 수 없습니다: "+err.Error(), basics.AuthValue)
			continue
		}
		info, err := os.Stat(resolved)
		switch {
		case err == nil && !info.IsDir():
			result.errors[directory.field] = "폴더 경로를 입력하세요."
		case errors.Is(err, os.ErrNotExist):
			result.missing = append(result.missing, missingDirectory{field: directory.field, path: resolved})
		case err != nil:
			result.errors[directory.field] = safeText("경로를 읽을 수 없습니다: "+err.Error(), basics.AuthValue)
		}
	}
	return result
}

func applyPathCheckError(result *pathCheckMsg, err error, basics Basics, suites []missingDirectory) {
	var pathError *PathError
	if !errors.As(err, &pathError) {
		result.errors["prepare"] = safeText(err.Error(), basics.AuthValue)
		return
	}
	field := recoverableField(pathError.Field, pathError.RawPath, suites)
	result.errors[field] = actionablePathError(pathError, basics)
}

func recoverableField(field, rawPath string, suites []missingDirectory) string {
	if field != "suite" && field != "selection" {
		return field
	}
	for _, suite := range suites {
		if suite.path == rawPath {
			return suite.field
		}
	}
	if len(suites) > 0 {
		return suites[0].field
	}
	return "prepare"
}

func actionablePathError(pathError *PathError, basics Basics) string {
	secret := basics.AuthValue
	if basics.AuthMode == AuthFile {
		secret = ""
	}
	detail := safeText(pathError.Detail, secret)
	if detail == "" {
		detail = "경로를 확인할 수 없습니다."
	}
	paths := make([]string, 0, 2)
	if pathError.RawPath != "" {
		paths = append(paths, "입력 "+safeFilesystemDisplay(pathError.RawPath, secret))
	}
	if pathError.ResolvedPath != "" && pathError.ResolvedPath != pathError.RawPath {
		paths = append(paths, "해석 "+safeFilesystemDisplay(pathError.ResolvedPath, secret))
	}
	if len(paths) > 0 {
		detail += " (" + strings.Join(paths, " · ") + ")"
	}
	switch pathError.Recovery {
	case RecoveryChooseFile:
		return detail + " · Ctrl+O로 파일을 선택하세요."
	case RecoveryChooseSuite:
		return detail + " · Ctrl+O로 모음 폴더를 선택하세요."
	case RecoveryChooseSet:
		return detail + " · Ctrl+O로 팩과 세트를 다시 선택하세요."
	case RecoveryImport:
		return detail + " · 팩을 다시 가져오거나 Ctrl+O로 선택하세요."
	case RecoveryRetry:
		return detail + " · 원인을 해결한 뒤 다시 시도하세요."
	default:
		return detail + " · 경로를 수정하세요."
	}
}

func checkRequiredFile(ctx context.Context, field, path string, exact bool, fieldErrors map[string]string) {
	if ctx.Err() != nil {
		return
	}
	resolved, err := resolvePath(path, exact)
	if err != nil {
		fieldErrors[field] = "auth.json 경로를 확인하세요."
		return
	}
	info, err := os.Stat(resolved)
	if errors.Is(err, os.ErrNotExist) {
		fieldErrors[field] = "auth.json 파일이 없습니다. Ctrl+O로 파일을 선택하세요."
		return
	}
	if err != nil || info.IsDir() {
		fieldErrors[field] = "읽을 수 있는 auth.json 파일을 선택하세요."
	}
}

func checkRequiredDirectory(ctx context.Context, field, path string, exact bool, label string, fieldErrors map[string]string) {
	if ctx.Err() != nil {
		return
	}
	resolved, err := resolvePath(path, exact)
	if err != nil {
		fieldErrors[field] = label + "를 확인하세요."
		return
	}
	info, err := os.Stat(resolved)
	if errors.Is(err, os.ErrNotExist) {
		fieldErrors[field] = label + "가 없습니다. Ctrl+O로 올바른 폴더를 선택하세요."
		return
	}
	if err != nil || !info.IsDir() {
		fieldErrors[field] = label + "는 읽을 수 있는 폴더여야 합니다."
	}
}

func (m model) receivePathCheck(msg pathCheckMsg) (model, tea.Cmd) {
	if msg.id != m.pathCheckID || !m.checkingPaths {
		return m, nil
	}
	m.checkingPaths = false
	if m.cancelPathCheck != nil {
		m.cancelPathCheck()
		m.cancelPathCheck = nil
	}
	for field, message := range msg.errors {
		m.errors[field] = message
	}
	if len(msg.errors) > 0 {
		m.message = "표시된 로컬 경로를 수정한 뒤 다시 시도하세요."
		m.focusError()
		return m, nil
	}
	if len(msg.missing) > 0 {
		m.confirmation = &confirmationState{id: msg.id, intent: msg.intent, missing: msg.missing}
		m.focus = slicesIndex(m.fields(), "confirm")
		m.syncFocus()
		m.message = "없는 저장 폴더는 확인 후에만 만듭니다."
		return m, nil
	}
	return m.resumePathCheckedAction(msg.intent)
}

func (m model) resumePathCheckedAction(intent pathCheckIntent) (model, tea.Cmd) {
	switch intent {
	case pathCheckPrepare:
		return m.startPreparation()
	case pathCheckStart:
		m.started = true
		return m, tea.Quit
	default:
		return m, nil
	}
}

func resolvePickerPath(path string) (string, error) {
	return resolvePath(path, false)
}

func resolvePath(value string, exact bool) (string, error) {
	path := value
	if !exact {
		path = strings.TrimSpace(path)
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
	}
	return filepath.Abs(path)
}

func isRemoteSource(source string) bool {
	trimmed := strings.TrimSpace(source)
	return strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "git::https://") || strings.HasPrefix(trimmed, "selection::")
}

func slicesIndex(values []string, value string) int {
	for index, candidate := range values {
		if candidate == value {
			return index
		}
	}
	return 0
}
