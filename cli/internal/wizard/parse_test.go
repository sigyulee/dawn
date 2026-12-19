package wizard

import (
	"fmt"
	"strings"
	"testing"
)

func TestRuntimeRejectsInvalidNumbers(t *testing.T) {
	// Given
	values := map[string]string{"model": "custom-model", "effort": "xhigh", "samples": "1", "timeout": "3600", "retry": "0"}
	for _, field := range []string{"samples", "timeout", "retry"} {
		t.Run(field, func(t *testing.T) {
			copyValues := make(map[string]string)
			for key, value := range values {
				copyValues[key] = value
			}
			copyValues[field] = "-1"
			// When
			_, errors := parseRuntime(copyValues, Draft{})
			// Then
			if errors[field] == "" {
				t.Fatalf("invalid %s accepted", field)
			}
		})
	}
}

func TestRuntimeAcceptsCustomModel(t *testing.T) {
	// Given
	values := map[string]string{"model": "my-org/experimental", "effort": "xhigh", "samples": "2", "timeout": "123", "retry": "4"}
	// When
	draft, errors := parseRuntime(values, Draft{})
	// Then
	if len(errors) != 0 || draft.Model != values["model"] || draft.Samples != 2 {
		t.Fatalf("custom settings rejected: %v", errors)
	}
}

func TestProgressRemovesControlSequencesAndSecrets(t *testing.T) {
	// Given
	raw := "fetch\x1b]52;c;payload\a \x1b[31msk-secret\x1b[0m\nnext\rline"
	// When
	got := safeText(raw, "sk-secret")
	// Then
	if strings.ContainsAny(got, "\x1b\a\n\r") || strings.Contains(got, "sk-secret") || strings.Contains(got, "payload") {
		t.Fatalf("unsafe output: %q", got)
	}
}

func TestResultDebugRedactsCredentials(t *testing.T) {
	// Given
	result := Result{Draft: Draft{Basics: Basics{AuthValue: "sk-secret"}}}
	// When
	got := fmt.Sprintf("%v %+v %#v", result, result, result)
	// Then
	if strings.Contains(got, "sk-secret") {
		t.Fatal("credential present in debug formatting")
	}
}

func TestWizardRejectsAccidentalMillionAgentConcurrency(t *testing.T) {
	m := fixture()
	input := m.inputs["concurrency"]
	input.SetValue("1000000")
	m.inputs["concurrency"] = input
	if m.parseBasics() || m.errors["concurrency"] == "" {
		t.Fatal("unbounded concurrency accepted")
	}
}
