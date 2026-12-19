package wizard

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func Test_PreparationCompletion_preserves_all_emitted_progress_in_order(t *testing.T) {
	// Given
	m := fixture()
	m.config.Prepare = func(_ context.Context, _ Basics, emit func(Progress)) (Prepared, error) {
		emit(Progress{Stage: "Authentication", Message: "first"})
		emit(Progress{Stage: "Suites", Message: "second"})
		emit(Progress{Stage: "Docker", Message: "third"})
		return Prepared{ID: "ordered", CaseCount: 1}, nil
	}
	m, command := m.startPreparation()
	defer func() {
		if m.cancelPreparation != nil {
			m.cancelPreparation()
		}
	}()

	// When — deterministically let backend work finish before the first UI receive.
	m = drivePreparationCommands(t, m, command)

	// Then
	want := []string{"Authentication: first", "Suites: second", "Docker: third"}
	if !m.ready || m.prepared.ID != "ordered" || !slices.Equal(m.logs, want) {
		t.Fatalf("terminal completion overtook progress: ready=%v prepared=%q logs=%q", m.ready, m.prepared.ID, m.logs)
	}
}

func Test_PreparationEmitter_ignores_callback_started_after_prepare_returns(t *testing.T) {
	// Given
	releaseLate := make(chan struct{})
	lateReturned := make(chan struct{})
	m := fixture()
	m.config.Prepare = func(_ context.Context, _ Basics, emit func(Progress)) (Prepared, error) {
		go func() {
			<-releaseLate
			emit(Progress{Stage: "Late", Message: "must be ignored"})
			close(lateReturned)
		}()
		return Prepared{ID: "complete", CaseCount: 1}, nil
	}
	m, command := m.startPreparation()
	batch, ok := command().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatal("expected backend work and ordered event receiver")
	}
	workMessage := batch[0]()

	// When
	close(releaseLate)
	select {
	case <-lateReturned:
	case <-time.After(time.Second):
		t.Fatal("callback remained blocked after Prepare returned")
	}
	firstEvent := batch[1]()
	next, following := m.Update(firstEvent)
	m = requireModel(t, next)
	if workMessage != nil {
		next, _ = m.Update(workMessage)
		m = requireModel(t, next)
	}
	if following != nil && !m.ready {
		next, _ = m.Update(following())
		m = requireModel(t, next)
	}

	// Then
	if !m.ready || len(m.logs) != 0 {
		t.Fatalf("post-return callback changed terminal state: ready=%v logs=%q", m.ready, m.logs)
	}
}

func Test_ProgressDetail_preserves_sanitized_tail_beyond_500_cells(t *testing.T) {
	// Given
	tail := "PROGRESS-TAIL-AFTER-500"
	secret := "private-progress-secret"
	m := fixture()
	m.draft.AuthValue = secret
	m.generation = 4
	m.preparing = true
	m.prepContext = context.Background()
	message := strings.Repeat("긴 준비 메시지 ", 90) + secret + "\x1b[31m" + tail

	// When
	m, _ = m.receiveProgress(progressMsg{generation: 4, progress: Progress{Stage: "Docker", Message: message}})
	m.focus = slicesIndex(m.fields(), "prepare")
	m.syncFocus()
	m = m.openDetail()
	detail := ansi.Strip(strings.Join(m.detailLines(), "\n"))

	// Then
	if !strings.Contains(detail, tail) || strings.Contains(detail, secret) || strings.Contains(detail, "\x1b") {
		t.Fatalf("progress detail was truncated or unsafe: tail=%v secret=%v", strings.Contains(detail, tail), strings.Contains(detail, secret))
	}
}

func Test_PreparationErrorDetail_preserves_tail_beyond_500_cells(t *testing.T) {
	// Given
	tail := "ERROR-TAIL-AFTER-500"
	m := fixture()
	m.generation = 5
	m.preparing = true
	m.cancelPreparation = func() {}
	longError := strings.Repeat("실패 원인과 복구 안내 ", 80) + tail

	// When
	m, _ = m.receivePrepared(preparedMsg{generation: 5, err: errors.New(longError)})
	m.focus = slicesIndex(m.fields(), "prepare")
	m.syncFocus()
	m = m.openDetail()
	detail := ansi.Strip(strings.Join(m.detailLines(), "\n"))

	// Then
	if !strings.Contains(detail, tail) {
		t.Fatalf("preparation error detail lost recoverable tail: %q", detail)
	}
}

func drivePreparationCommands(t *testing.T, m model, command tea.Cmd) model {
	t.Helper()
	batch, ok := command().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatal("expected backend work and ordered event receiver")
	}
	if message := batch[0](); message != nil {
		next, _ := m.Update(message)
		m = requireModel(t, next)
	}
	nextCommand := batch[1]
	for range 8 {
		if nextCommand == nil {
			break
		}
		message := nextCommand()
		if message == nil {
			break
		}
		next, following := m.Update(message)
		m = requireModel(t, next)
		nextCommand = following
		if m.ready && len(m.logs) == 3 {
			break
		}
	}
	return m
}
