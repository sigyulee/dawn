package wizard

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
)

func Run(ctx context.Context, config Config) (Result, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	final, err := tea.NewProgram(newModel(ctx, config), tea.WithContext(ctx)).Run()
	if err != nil {
		return Result{}, fmt.Errorf("onboarding: %w", err)
	}
	m, ok := final.(model)
	if !ok {
		return Result{}, fmt.Errorf("onboarding returned an unexpected model")
	}
	if !m.started || m.cancelled {
		return Result{}, ErrCancelled
	}
	return Result{Draft: m.draft, Prepared: m.prepared}, nil
}
