package wizard

import (
	"context"
	"errors"
	"sync"

	tea "charm.land/bubbletea/v2"
)

type preparedMsg struct {
	generation int
	prepared   Prepared
	err        error
}

type progressMsg struct {
	generation int
	progress   Progress
}

type preparationEventKind uint8

const (
	preparationProgress preparationEventKind = iota + 1
	preparationComplete
)

type preparationEvent struct {
	kind     preparationEventKind
	progress Progress
	prepared Prepared
	err      error
}

func (m model) beginPreparation() (model, tea.Cmd) {
	if !m.parseBasics() {
		m.focusError()
		return m, nil
	}
	if m.cancelPreparation != nil {
		m.cancelPreparation()
		m.cancelPreparation = nil
	}
	m.generation++
	m.preparing, m.ready = false, false
	m.prepared, m.preparedKey = Prepared{}, ""
	m.prepError, m.logs = "", nil
	m.editing = ""
	return m.beginPathCheck(pathCheckPrepare)
}

func (m model) startPreparation() (model, tea.Cmd) {
	m.prepContext, m.cancelPreparation = context.WithCancel(m.ctx)
	m.events = make(chan preparationEvent, 64)
	m.preparing, m.ready = true, false
	m.prepared, m.prepError, m.logs = Prepared{}, "", nil
	m.preparedKey, m.message = "", ""
	m.syncFocus()
	ctx, generation, events := m.prepContext, m.generation, m.events
	config, basics := m.config, m.draft.Basics
	work := func() tea.Msg {
		var emitMu sync.Mutex
		acceptingProgress := true
		emit := func(progress Progress) {
			emitMu.Lock()
			defer emitMu.Unlock()
			if !acceptingProgress {
				return
			}
			progress.Stage = safeText(progress.Stage, basics.AuthValue)
			progress.Message = safeText(progress.Message, basics.AuthValue)
			select {
			case events <- preparationEvent{kind: preparationProgress, progress: progress}:
			case <-ctx.Done():
			}
		}
		var prepared Prepared
		var err error
		if config.ValidateAuth != nil {
			emit(Progress{Stage: "Authentication", Message: "Checking selected credentials"})
			err = config.ValidateAuth(ctx, basics)
		}
		if err == nil {
			if config.Prepare == nil {
				err = errors.New("preparation backend is unavailable")
			} else {
				prepared, err = config.Prepare(ctx, basics, emit)
			}
		}
		emitMu.Lock()
		acceptingProgress = false
		emitMu.Unlock()
		select {
		case events <- preparationEvent{kind: preparationComplete, prepared: prepared, err: err}:
		case <-ctx.Done():
		}
		return nil
	}
	return m, tea.Batch(work, waitPreparationEvent(ctx, events, generation))
}

func waitPreparationEvent(ctx context.Context, events <-chan preparationEvent, generation int) tea.Cmd {
	return func() tea.Msg {
		select {
		case event := <-events:
			switch event.kind {
			case preparationProgress:
				return progressMsg{generation: generation, progress: event.progress}
			case preparationComplete:
				return preparedMsg{generation: generation, prepared: event.prepared, err: event.err}
			default:
				return nil
			}
		case <-ctx.Done():
			return nil
		}
	}
}

func (m model) receiveProgress(msg progressMsg) (model, tea.Cmd) {
	if msg.generation != m.generation || !m.preparing {
		return m, nil
	}
	line := safeText(msg.progress.Stage+": "+msg.progress.Message, m.draft.AuthValue)
	m.logs = append(m.logs, line)
	if len(m.logs) > 12 {
		m.logs = m.logs[len(m.logs)-12:]
	}
	return m, waitPreparationEvent(m.prepContext, m.events, m.generation)
}

func (m model) receivePrepared(msg preparedMsg) (model, tea.Cmd) {
	if msg.generation != m.generation || !m.preparing {
		return m, nil
	}
	if m.cancelPreparation != nil {
		m.cancelPreparation()
		m.cancelPreparation = nil
	}
	m.preparing = false
	if msg.err != nil {
		var pathError *PathError
		if errors.As(msg.err, &pathError) {
			suites := make([]missingDirectory, 0, len(m.suiteIDs))
			for _, field := range m.suiteIDs {
				suites = append(suites, missingDirectory{field: field, path: m.inputValue(field)})
			}
			field := recoverableField(pathError.Field, pathError.RawPath, suites)
			m.prepError = actionablePathError(pathError, m.draft.Basics)
			m.errors[field] = m.prepError
			m.focusError()
			return m, nil
		}
		m.prepError = safeText(msg.err.Error(), m.draft.AuthValue)
		return m, nil
	}
	m.prepared, m.ready = msg.prepared, true
	m.preparedKey = PreparationKey(m.draft.Basics)
	return m, nil
}
