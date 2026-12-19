package wizard

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"dawn.local/dawn/runner/runner-core/platform"
)

type model struct {
	ctx                                  context.Context
	config                               Config
	draft                                Draft
	inputs                               map[string]textinput.Model
	canonicalPaths                       map[string]canonicalPathValue
	suiteIDs                             []string
	nextSuite                            int
	focus                                int
	editing                              string
	darkBackground                       bool
	width, height                        int
	errors                               map[string]string
	message                              string
	generation                           int
	prepContext                          context.Context
	cancelPreparation                    context.CancelFunc
	events                               chan preparationEvent
	logs                                 []string
	prepared                             Prepared
	preparedKey                          string
	ready, preparing, started, cancelled bool
	prepError                            string
	pathCheckID                          int
	cancelPathCheck                      context.CancelFunc
	checkingPaths                        bool
	picker                               pickerState
	confirmation                         *confirmationState
	detail                               *detailState
}

func newModel(ctx context.Context, config Config) model {
	d := config.Defaults
	if d.AuthMode == "" {
		d.AuthMode = AuthFile
	}
	if d.Model == "" {
		d.Model = "gpt-5.4"
	}
	if d.Effort == "" {
		d.Effort = "xhigh"
	}
	if d.ExecutionMode == "" {
		d.ExecutionMode = "full"
	}
	if d.TargetPlatform == "" {
		d.TargetPlatform = platform.TargetAuto
	}
	if d.ExecutionProfile == "" {
		d.ExecutionProfile = "ordinary"
	}
	if d.CodexVersion == "" {
		d.CodexVersion = "latest"
	}
	if d.Concurrency == 0 {
		d.Concurrency = 1
	}
	if d.Samples == 0 {
		d.Samples = 1
	}
	if d.TimeoutSeconds == 0 {
		d.TimeoutSeconds = 3600
	}
	m := model{ctx: ctx, config: config, draft: d, inputs: make(map[string]textinput.Model), canonicalPaths: make(map[string]canonicalPathValue), darkBackground: true, width: 80, height: 24, errors: make(map[string]string)}
	values := map[string]string{
		"name": d.Name, "credential": d.AuthValue, "concurrency": strconv.Itoa(d.Concurrency),
		"output": d.OutputRoot, "cache": d.CacheRoot, "scratch": d.ScratchRoot,
		"archive": d.ImageArchiveDir, "volume": d.VolumeRoot, "docker": d.DockerContext,
		"model": d.Model, "effort": d.Effort, "samples": strconv.Itoa(d.Samples),
		"timeout": strconv.Itoa(d.TimeoutSeconds), "retry": strconv.Itoa(d.RetryCount),
		"codex-version":  d.CodexVersion,
		"agent-deadline": optionalInt(d.AgentDeadlineSeconds),
		"input-stop":     optionalInt64(d.ObservedInputTokens), "output-stop": optionalInt64(d.ObservedOutputTokens),
		"total-stop": optionalInt64(d.ObservedTotalTokens),
	}
	for key, value := range values {
		m.addInput(key, value)
	}
	for _, suite := range d.Suites {
		m.addSuite(suite)
	}
	if len(m.suiteIDs) == 0 {
		m.addSuite("")
	}
	m.syncFocus()
	return m
}

func (m *model) addInput(id, value string) {
	input := textinput.New()
	input.Prompt = ""
	input.CharLimit = 4096
	input.SetVirtualCursor(false)
	display := value
	_, selectable := m.pickerMode(id)
	if selectable {
		display = m.safePathDisplay(value)
	}
	input.SetValue(display)
	m.inputs[id] = input
	if strings.TrimSpace(value) != "" && (selectable || m.isLiteralFilesystemInput(id, value)) {
		m.canonicalPaths[id] = canonicalPathValue{raw: value, display: input.Value()}
	}
}

func (m *model) addSuite(value string) {
	id := fmt.Sprintf("suite%d", m.nextSuite)
	m.nextSuite++
	m.suiteIDs = append(m.suiteIDs, id)
	m.addInput(id, value)
}

func (m model) fields() []string {
	fields := []string{"name", "auth", "credential"}
	fields = append(fields, m.suiteIDs...)
	fields = append(fields,
		"add-suite", "concurrency",
		"output", "cache", "scratch", "archive", "volume", "docker", "target",
		"model", "effort", "samples", "timeout", "retry", "execution", "failfast", "profile", "codex-version",
		"agent-deadline", "input-stop", "output-stop", "total-stop",
	)
	if m.confirmation != nil {
		fields = append(fields, "confirm")
	}
	return append(fields, "prepare", "start", "cancel")
}

func optionalInt(value int) string {
	if value == 0 {
		return ""
	}
	return strconv.Itoa(value)
}

func optionalInt64(value int64) string {
	if value == 0 {
		return ""
	}
	return strconv.FormatInt(value, 10)
}

func (m *model) syncFocus() {
	fields := m.fields()
	m.focus = max(0, min(m.focus, len(fields)-1))
	for id, input := range m.inputs {
		input.Blur()
		if id == "credential" {
			input.EchoMode = textinput.EchoNormal
			if m.draft.AuthMode != AuthFile {
				input.EchoMode = textinput.EchoPassword
				input.EchoCharacter = '•'
			}
		}
		input.SetWidth(max(8, m.formWidth()-20))
		if id == fields[m.focus] && id == m.editing {
			input.Focus()
		}
		m.inputs[id] = input
	}
}

func (m model) values() map[string]string {
	values := make(map[string]string, len(m.inputs))
	for id := range m.inputs {
		values[id] = m.inputValue(id)
	}
	return values
}

func (m *model) parseBasics() bool {
	v := m.values()
	b := m.draft.Basics
	b.Name, b.AuthValue = strings.TrimSpace(v["name"]), m.parsedInputValue("credential")
	b.OutputRoot, b.CacheRoot, b.ScratchRoot = m.parsedInputValue("output"), m.parsedInputValue("cache"), m.parsedInputValue("scratch")
	b.ImageArchiveDir, b.VolumeRoot, b.DockerContext = m.parsedInputValue("archive"), m.parsedInputValue("volume"), strings.TrimSpace(m.parsedInputValue("docker"))
	b.Suites = nil
	m.errors = make(map[string]string)
	if b.Name == "" {
		m.errors["name"] = "실행 이름을 입력하세요."
	}
	if b.AuthValue == "" && b.AuthMode == AuthFile {
		m.errors["credential"] = "기존 auth.json 파일 경로를 입력하세요."
	}
	for _, id := range m.suiteIDs {
		value := m.parsedInputValue(id)
		if value != "" {
			b.Suites = append(b.Suites, value)
		}
	}
	if len(b.Suites) == 0 {
		m.errors[m.suiteIDs[0]] = "평가 모음 주소나 로컬 경로를 하나 이상 입력하세요."
	}
	concurrency, err := strconv.Atoi(strings.TrimSpace(v["concurrency"]))
	if err != nil || concurrency < 1 || concurrency > MaxConcurrentAgents {
		m.errors["concurrency"] = "동시 실행 수는 1에서 256 사이의 정수여야 합니다."
	}
	b.Concurrency = concurrency
	m.draft.Basics = b
	return len(m.errors) == 0
}

func (m model) Init() tea.Cmd {
	return func() tea.Msg { return tea.RequestBackgroundColor() }
}

func (m model) start() (model, tea.Cmd) {
	if !m.parseBasics() {
		m.focusError()
		return m, nil
	}
	m.draft, m.errors = parseRuntime(m.values(), m.draft)
	if len(m.errors) != 0 {
		m.focusError()
		return m, nil
	}
	if !m.ready || m.prepared.ID == "" {
		m.message = "준비가 완료된 뒤 실행할 수 있습니다."
		return m, nil
	}
	if PreparationKey(m.draft.Basics) != m.preparedKey {
		m.invalidatePreparation("준비 설정이 달라졌습니다. 다시 준비하세요.")
		return m, nil
	}
	return m.beginPathCheck(pathCheckStart)
}

func (m *model) focusError() {
	for i, id := range m.fields() {
		if m.errors[id] != "" {
			m.focus = i
			m.syncFocus()
			return
		}
	}
}
