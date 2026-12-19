package wizard

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestProgramStartsPreparedRunThroughKeyboardInput(t *testing.T) {
	// Given
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	suitePath := filepath.Join(root, "suite")
	if err := os.Mkdir(suitePath, 0o700); err != nil {
		t.Fatal(err)
	}
	m := newModel(ctx, Config{Defaults: Draft{Basics: Basics{Name: "run", AuthMode: CodexToken, AuthValue: "secret", Suites: []string{suitePath}, Concurrency: 2}}, Prepare: func(ctx context.Context, basics Basics, emit func(Progress)) (Prepared, error) {
		emit(Progress{Stage: "Suite", Message: "Validated local fixture"})
		return Prepared{ID: "fixture-preparation", SuitePaths: basics.Suites, CaseCount: 2}, nil
	}})
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	var output bytes.Buffer
	prepared := make(chan struct{}, 1)
	program := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(reader), tea.WithOutput(&output), tea.WithWindowSize(80, 24), tea.WithEnvironment([]string{"TERM=xterm-256color"}), tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		if _, ok := msg.(preparedMsg); ok {
			select {
			case prepared <- struct{}{}:
			default:
			}
		}
		return msg
	}))
	type outcome struct {
		model tea.Model
		err   error
	}
	finished := make(chan outcome, 1)
	go func() { final, err := program.Run(); finished <- outcome{final, err} }()
	prepareIndex := slices.Index(m.fields(), "prepare")
	modelIndex := slices.Index(m.fields(), "model")
	// When — input bytes pass through the actual terminal event parser.
	if _, err := io.WriteString(writer, "\r\x15한글 실험\r"+strings.Repeat("\t", prepareIndex)+"\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-prepared:
	case <-ctx.Done():
		<-finished
		t.Fatalf("preparation never finished; output=%q", output.String())
	}
	distance := prepareIndex - modelIndex
	if _, err := io.WriteString(writer, strings.Repeat("\x1b[A", distance)+"\r\x15gpt-5.4-preview\r"+strings.Repeat("\x1b[B", distance)+"\x1b[C\r"); err != nil {
		t.Fatal(err)
	}
	// Then
	select {
	case result := <-finished:
		if result.err != nil {
			t.Fatal(result.err)
		}
		final := requireModel(t, result.model)
		if !final.started || final.prepared.ID != "fixture-preparation" || final.draft.Model != "gpt-5.4-preview" || final.draft.Name != "한글 실험" {
			t.Fatal("keyboard flow did not return prepared settings")
		}
	case <-ctx.Done():
		t.Fatal("keyboard flow did not terminate")
	}
}
