package app

import (
	"bytes"
	"context"
	"testing"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

func TestRunCodexAPIKeyFlagPreservesNativeEnv(t *testing.T) {
	captured := captureRunEngine(t)
	old := compileBundle
	t.Cleanup(func() { compileBundle = old })
	compileBundle = func(compiler.CompileInput) (runbundle.Bundle, error) {
		return runbundle.Bundle{ResolvedSnapshot: runbundle.ResolvedSnapshot{Execution: runbundle.Execution{MaxConcurrency: 1}}}, nil
	}
	var out bytes.Buffer
	err := New(&out, &out).Run(context.Background(), []string{"run", "--suite", "fixture", "--agent-config", "fixture", "--eval", "fixture", "--agent-server-binary", "fixture", "--auth-mode", "codex_api_key", "--agent-env", "CODEX_API_KEY=fixture-native-key"})
	if err != nil {
		t.Fatal(err)
	}
	if captured.executor.AuthMode != "codex_api_key" || captured.executor.Env["CODEX_API_KEY"] != "fixture-native-key" || captured.executor.Env["CODEX_ACCESS_TOKEN"] != "" {
		t.Fatal("native Codex API key changed into another credential type")
	}
	if len(captured.source.submitInput.Bundle.ResolvedSnapshot.RunDefaults.Env) != 0 {
		t.Fatal("credential entered bundle")
	}
}

func TestCodexAPIKeyPreviewKeepsCredentialTypeDistinct(t *testing.T) {
	spec := buildRunConfirmationSpec("codex", "run", "output", "", []localexecutor.AuthPreview{{RequiredEnv: "CODEX_API_KEY", Mode: localexecutor.AuthPreviewModeAPIKey}}, 0, runbundle.ExecutionModeFull, nil)
	if len(spec.Auth) != 1 || spec.Auth[0].Requirement != "CODEX_API_KEY" || spec.Auth[0].Method != "Codex API key" {
		t.Fatalf("incorrect native key preview: %+v", spec.Auth)
	}
}
