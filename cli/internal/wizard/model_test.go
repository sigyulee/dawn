package wizard

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func fixture() model {
	return newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: AuthFile, AuthValue: "/auth.json", Suites: []string{"/suite"}, Concurrency: 2}}})
}

func TestPreparationStartsAsynchronouslyAfterPathPreflight(t *testing.T) {
	// Given
	m := fixture()
	called := false
	m.config.Prepare = func(context.Context, Basics, func(Progress)) (Prepared, error) { called = true; return Prepared{}, nil }
	// When
	m, cmd := m.startPreparation()
	defer m.cancelPreparation()
	// Then
	if !m.preparing || cmd == nil || called {
		t.Fatal("preparation must execute asynchronously")
	}
}

func TestInvalidationCancelsAndIgnoresLatePreparation(t *testing.T) {
	// Given
	m := fixture()
	m, _ = m.startPreparation()
	ctx := m.prepContext
	oldGeneration := m.generation
	// When
	m.invalidatePreparation("changed")
	next, _ := m.Update(preparedMsg{generation: oldGeneration, prepared: Prepared{CaseCount: 99}})
	m = requireModel(t, next)
	// Then
	if ctx.Err() == nil || m.ready || m.prepared.CaseCount != 0 {
		t.Fatal("stale preparation escaped cancellation")
	}
}

func TestStartWaitsForPreparation(t *testing.T) {
	// Given
	m := fixture()
	// When
	m, cmd := m.start()
	// Then
	if m.started || cmd != nil {
		t.Fatal("start accepted without ready preparation")
	}
}

func TestPreparationFailureCanRetry(t *testing.T) {
	// Given
	m := newModel(context.Background(), Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, Suites: []string{"https://example.com/suite"}, Concurrency: 1}}})
	m, check := m.beginPreparation()
	next, command := m.Update(check())
	m = requireModel(t, next)
	if command == nil {
		t.Fatal("path preflight did not start preparation")
	}
	old := m.generation
	next, _ = m.Update(preparedMsg{generation: old, err: errors.New("Docker unavailable")})
	m = requireModel(t, next)
	// When
	m, retryCheck := m.beginPreparation()
	// Then
	if m.prepError != "" || m.generation == old || retryCheck == nil || m.ready {
		t.Fatal("retry did not create a clean preparation job")
	}
}

func requireModel(t *testing.T, value tea.Model) model {
	t.Helper()
	m, ok := value.(model)
	if !ok {
		t.Fatal("unexpected model type")
	}
	return m
}

func TestCancellationUnblocksFullProgressQueue(t *testing.T) {
	// Given
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	m := fixture()
	m.ctx = ctx
	queueFull := make(chan struct{})
	prepareReturned := make(chan error, 1)
	m.config.Prepare = func(ctx context.Context, _ Basics, emit func(Progress)) (Prepared, error) {
		for range 64 {
			emit(Progress{Stage: "Suite", Message: "Checking"})
		}
		close(queueFull)
		emit(Progress{Stage: "Suite", Message: "Queue was full"})
		err := ctx.Err()
		prepareReturned <- err
		return Prepared{}, err
	}
	m, cmd := m.startPreparation()
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("expected preparation batch")
	}
	finished := make(chan tea.Msg, 1)
	go func() { finished <- batch[0]() }()
	select {
	case <-queueFull:
	case <-ctx.Done():
		t.Fatal("queue did not fill")
	}
	// When
	m.invalidatePreparation("changed")
	// Then
	select {
	case err := <-prepareReturned:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("preparation did not observe cancellation")
		}
	case <-ctx.Done():
		t.Fatal("cancelled progress emitter remained blocked")
	}
	select {
	case result := <-finished:
		if result != nil {
			t.Fatalf("cancelled worker returned unexpected UI message: %#v", result)
		}
	case <-ctx.Done():
		t.Fatal("cancelled preparation worker did not return")
	}
}

func TestProgressHistoryIsBoundedAndSettingsStayEditable(t *testing.T) {
	// Given
	m := fixture()
	m, _ = m.startPreparation()
	defer m.cancelPreparation()
	for range 100 {
		m, _ = m.receiveProgress(progressMsg{generation: m.generation, progress: Progress{Stage: "Suite", Message: "Fetched"}})
	}
	// When
	m.focus = slices.Index(m.fields(), "model")
	m.syncFocus()
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = requireModel(t, next)
	next, _ = m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	m = requireModel(t, next)
	// Then
	if len(m.logs) != 12 || m.inputs["model"].Value() != "gpt-5.4z" || !m.preparing {
		t.Fatal("preparation interrupted model editing or grew history without bound")
	}
}
