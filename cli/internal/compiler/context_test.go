package compiler

import (
	"context"
	"errors"
	"testing"

	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestSuitePreparationStopsBetweenCases(t *testing.T) {
	root := t.TempDir()
	createSuiteWithCases(t, root, []string{"one", "two"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	completed, started := 0, 0
	_, err := PrepareSuitesContext(ctx, []SuiteInput{{Path: root}}, runbundle.ExecutionModeFull, func(p CompileProgress) {
		if p.Stage == CompileStageCaseStart {
			started++
		}
		if p.Stage == CompileStageCaseDone {
			completed++
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || started != 1 || completed != 1 {
		t.Fatalf("packaging continued after cancel: starts=%d done=%d err=%v", started, completed, err)
	}
}
