package wizard

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestAuthSelectorCyclesFourDistinctModesAndClearsCredential(t *testing.T) {
	m := fixture()
	m.focus = slices.Index(m.fields(), "auth")
	for _, want := range []AuthMode{CodexKey, OpenAIKey, CodexToken, AuthFile} {
		input := m.inputs["credential"]
		input.SetValue("previous-secret")
		m.inputs["credential"] = input
		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = requireModel(t, next)
		if m.draft.AuthMode != want || m.inputs["credential"].Value() != "" {
			t.Fatalf("wrong mode or retained credential: %s", m.draft.AuthMode)
		}
	}
	if string(CodexToken) != "codex_token" || string(CodexKey) != "codex_key" {
		t.Fatal("saved credential mode changed meaning")
	}
}

func TestLeftArrowSelectsPreviousAuthenticationMode(t *testing.T) {
	m := fixture()
	m.focus = slices.Index(m.fields(), "auth")
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = requireModel(t, next)
	if m.draft.AuthMode != CodexToken {
		t.Fatalf("left did not select previous mode: %s", m.draft.AuthMode)
	}
}
