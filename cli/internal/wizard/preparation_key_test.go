package wizard

import (
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/platform"
)

func Test_PreparationKey_changes_for_each_preparation_input(t *testing.T) {
	// Given
	base := Basics{
		Name:            "run-a",
		AuthMode:        CodexToken,
		AuthValue:       "private-token",
		Suites:          []string{"suite-a", "suite-b"},
		Concurrency:     3,
		OutputRoot:      "/runs/a",
		CacheRoot:       "/cache/a",
		ScratchRoot:     "/scratch/a",
		ImageArchiveDir: "/archives/a",
		VolumeRoot:      "/samples/a",
		DockerContext:   "desktop-linux",
		TargetPlatform:  platform.TargetAuto,
	}
	tests := []struct {
		name   string
		mutate func(*Basics)
	}{
		{"auth mode", func(value *Basics) { value.AuthMode = OpenAIKey }},
		{"auth value", func(value *Basics) { value.AuthValue = "other-token" }},
		{"suite value", func(value *Basics) { value.Suites[0] = "suite-c" }},
		{"suite order", func(value *Basics) { value.Suites[0], value.Suites[1] = value.Suites[1], value.Suites[0] }},
		{"cache root", func(value *Basics) { value.CacheRoot = "/cache/b" }},
		{"scratch root", func(value *Basics) { value.ScratchRoot = "/scratch/b" }},
		{"image archive", func(value *Basics) { value.ImageArchiveDir = "/archives/b" }},
		{"docker context", func(value *Basics) { value.DockerContext = "remote" }},
		{"target platform", func(value *Basics) { value.TargetPlatform = platform.Target(platform.PlatformLinuxARM64) }},
		{"concurrency", func(value *Basics) { value.Concurrency = 4 }},
	}
	wantDifferentFrom := PreparationKey(base)

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed := base
			changed.Suites = append([]string(nil), base.Suites...)

			// When
			test.mutate(&changed)
			got := PreparationKey(changed)

			// Then
			if got == wantDifferentFrom {
				t.Fatalf("preparation input %q did not affect key", test.name)
			}
		})
	}
}

func Test_PreparationKey_ignores_runtime_only_basics(t *testing.T) {
	// Given
	base := Basics{AuthMode: AuthFile, AuthValue: "/auth.json", Suites: []string{"suite"}, Concurrency: 2, CacheRoot: "/cache", ScratchRoot: "/scratch", ImageArchiveDir: "/archives", DockerContext: "desktop-linux"}
	changed := base
	changed.Name = "a different run"
	changed.OutputRoot = "/different-output"
	changed.VolumeRoot = "/different-volume"

	// When
	got := PreparationKey(changed)

	// Then
	if got != PreparationKey(base) {
		t.Fatal("runtime-only Basics fields invalidated preparation")
	}
}

func Test_PreparationKey_does_not_expose_secret_plaintext(t *testing.T) {
	// Given
	secret := "sk-private-preparation-secret"
	basics := Basics{AuthMode: OpenAIKey, AuthValue: secret, Suites: []string{"suite"}, Concurrency: 1}

	// When
	got := PreparationKey(basics)

	// Then
	if got == "" || strings.Contains(got, secret) {
		t.Fatalf("unsafe preparation key %q", got)
	}
}
