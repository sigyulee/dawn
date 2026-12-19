package wizard

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"dawn.local/dawn/runner/runner-core/platform"
)

func (m model) moveFocus(delta int) model {
	fields := m.fields()
	if len(fields) == 0 {
		return m
	}
	m.focus = (m.focus + delta + len(fields)) % len(fields)
	m.editing = ""
	m.message = ""
	m.syncFocus()
	return m
}

func (m model) activate() (model, tea.Cmd) {
	id := m.fields()[m.focus]
	if _, ok := m.inputs[id]; ok {
		m.editing = id
		m.syncFocus()
		return m, nil
	}
	switch id {
	case "prepare":
		return m.beginPreparation()
	case "start":
		return m.start()
	case "cancel":
		return m.cancel()
	case "auth":
		return m.cycleAuth(1)
	case "failfast":
		m.draft.FailFast = !m.draft.FailFast
		m.cancelPendingPathCheck()
	case "execution":
		m.cycleExecution(1)
		m.cancelPendingPathCheck()
	case "target":
		m.cycleTarget(1)
	case "profile":
		m.cycleProfile(1)
		m.cancelPendingPathCheck()
	case "add-suite":
		m.addSuite("")
		m.invalidatePreparation("모음 목록이 변경되었습니다. 다시 준비하세요.")
		m.focus = slices.Index(m.fields(), m.suiteIDs[len(m.suiteIDs)-1])
		m.editing = m.suiteIDs[len(m.suiteIDs)-1]
	}
	m.syncFocus()
	return m, nil
}

func (m model) moveHorizontal(delta int) (model, tea.Cmd) {
	id := m.fields()[m.focus]
	switch id {
	case "auth":
		return m.cycleAuth(delta)
	case "execution":
		m.cycleExecution(delta)
		m.cancelPendingPathCheck()
		return m, nil
	case "target":
		return m.cycleTarget(delta)
	case "profile":
		m.cycleProfile(delta)
		m.cancelPendingPathCheck()
		return m, nil
	case "failfast":
		m.draft.FailFast = !m.draft.FailFast
		m.cancelPendingPathCheck()
		return m, nil
	case "prepare", "start", "cancel":
		actions := []string{"prepare", "start", "cancel"}
		index := slices.Index(actions, id)
		m.focus = slices.Index(m.fields(), actions[(index+delta+len(actions))%len(actions)])
		m.syncFocus()
		return m, nil
	default:
		return m, nil
	}
}

func (m model) cycleAuth(delta int) (model, tea.Cmd) {
	modes := []AuthMode{AuthFile, CodexKey, OpenAIKey, CodexToken}
	index := slices.Index(modes, m.draft.AuthMode)
	if index < 0 {
		index = 0
	}
	m.draft.AuthMode = modes[(index+delta+len(modes))%len(modes)]
	input := m.inputs["credential"]
	input.SetValue("")
	m.inputs["credential"] = input
	delete(m.canonicalPaths, "credential")
	m.invalidatePreparation("인증 방식이 변경되었습니다. 다시 준비하세요.")
	m.syncFocus()
	return m, nil
}

func (m *model) cycleExecution(delta int) {
	modes := []string{"full", "dry_run", "oracle_run"}
	index := slices.Index(modes, m.draft.ExecutionMode)
	if index < 0 {
		index = 0
	}
	m.draft.ExecutionMode = modes[(index+delta+len(modes))%len(modes)]
}

func (m model) cycleTarget(delta int) (model, tea.Cmd) {
	targets := []platform.Target{platform.TargetAuto, platform.Target(platform.PlatformLinuxARM64), platform.Target(platform.PlatformLinuxAMD64)}
	index := slices.Index(targets, m.draft.TargetPlatform)
	if index < 0 {
		index = 0
	}
	m.draft.TargetPlatform = targets[(index+delta+len(targets))%len(targets)]
	m.invalidatePreparation("대상 플랫폼이 변경되었습니다. 다시 준비하세요.")
	m.syncFocus()
	return m, nil
}

func (m *model) cycleProfile(delta int) {
	profiles := []string{"ordinary", "clean"}
	index := slices.Index(profiles, m.draft.ExecutionProfile)
	if index < 0 {
		index = 0
	}
	m.draft.ExecutionProfile = profiles[(index+delta+len(profiles))%len(profiles)]
}

func (m *model) invalidatePreparation(message string) {
	if m.cancelPreparation != nil {
		m.cancelPreparation()
		m.cancelPreparation = nil
	}
	if m.cancelPathCheck != nil {
		m.cancelPathCheck()
		m.cancelPathCheck = nil
	}
	m.generation++
	m.pathCheckID++
	m.preparing, m.checkingPaths, m.ready = false, false, false
	m.prepared, m.preparedKey = Prepared{}, ""
	m.prepError, m.logs = "", nil
	m.confirmation = nil
	m.message = message
}

func (m *model) cancelPendingPathCheck() {
	if !m.checkingPaths {
		return
	}
	if m.cancelPathCheck != nil {
		m.cancelPathCheck()
		m.cancelPathCheck = nil
	}
	m.pathCheckID++
	m.checkingPaths = false
	m.message = "설정이 변경되어 경로 확인을 중단했습니다. 다시 시도하세요."
}

func isPreparationField(id string) bool {
	return id == "credential" || id == "concurrency" || id == "cache" || id == "scratch" || id == "archive" || id == "docker" || id == "target" || strings.HasPrefix(id, "suite")
}

func (m model) cancel() (model, tea.Cmd) {
	if m.cancelPreparation != nil {
		m.cancelPreparation()
	}
	if m.cancelPathCheck != nil {
		m.cancelPathCheck()
	}
	m.cancelled = true
	return m, tea.Quit
}
