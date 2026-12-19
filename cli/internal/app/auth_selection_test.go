package app

import (
	"dawn.local/dawn/runner/runner-core/agentdef"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"testing"
)

func TestResumeUsesRecordedAuthenticationMode(t *testing.T) {
	var bundle runbundle.Bundle
	bundle.ResolvedSnapshot.Agent.Definition.Manifest.Name = "codex"
	bundle.ResolvedSnapshot.Agent.Config = agentdef.ConfigSpec{Input: map[string]any{"auth_mode": "codex_api_key"}}
	mode, err := runAuthSelection(bundle, "", "")
	if err != nil || mode != "codex_api_key" {
		t.Fatalf("saved authentication ignored: %s %v", mode, err)
	}
	mode, err = runAuthSelection(bundle, "openai_api_key", "")
	if err != nil || mode != "openai_api_key" {
		t.Fatal("explicit selection lost")
	}
	mode, err = runAuthSelection(bundle, "", "/selected/auth.json")
	if err != nil || mode != "auth_json" {
		t.Fatal("explicit auth file lost")
	}
}
