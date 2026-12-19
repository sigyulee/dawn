package localexecutor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestResolve_rebuilds_wrong_arch_cache_with_effective_platform(t *testing.T) {
	// Given
	input := imageresolver.ResolveInput{
		CaseID:         "native-build",
		TargetPlatform: platform.PlatformLinuxARM64,
		ImageBuild: &runbundle.CaseImageBuild{
			Context:           buildContextWithDockerfile(t),
			DockerfileRelPath: "Dockerfile",
		},
	}
	tag := buildTagFromBuildKey(imageresolver.BuildKey(input))
	state := filepath.Join(t.TempDir(), "built")
	commands := filepath.Join(t.TempDir(), "commands")
	armID := "sha256:" + strings.Repeat("a", 64)
	amdID := "sha256:" + strings.Repeat("b", 64)
	docker := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
printf '%%s\n' "$*" >> %q
if [ "$1" = "image" ] && [ "$2" = "inspect" ]; then
  if [ -f %q ]; then
    printf '{"ID":%q,"Os":"linux","Architecture":"arm64","RepoDigests":[]}'
  else
    printf '{"ID":%q,"Os":"linux","Architecture":"amd64","RepoDigests":[]}'
  fi
  exit 0
fi
if [ "$1" = "build" ]; then
  [ "$2" = "--platform" ] && [ "$3" = "linux/arm64" ] || exit 42
  touch %q
  exit 0
fi
echo unexpected >&2
exit 1
`, commands, state, armID, amdID, state))
	resolver, err := newLocalDockerImageResolver(docker)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	// When
	resolved, err := resolver.Resolve(context.Background(), input)

	// Then
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved != armID {
		t.Fatalf("wrong resolved image: got=%q want=%q", resolved, armID)
	}
	log, err := os.ReadFile(commands)
	if err != nil {
		t.Fatalf("read commands: %v", err)
	}
	if !strings.Contains(string(log), "build --platform linux/arm64 -t "+tag+" -f") {
		t.Fatalf("native platform missing from build: %s", log)
	}
}

func TestValidateDockerfileTarget_rejects_constant_amd64_base_for_native_arm64(t *testing.T) {
	// Given
	path := filepath.Join(t.TempDir(), "Dockerfile")
	if err := os.WriteFile(path, []byte("FROM --platform=linux/amd64 alpine:3.21\nRUN true\n"), 0o600); err != nil {
		t.Fatalf("write Dockerfile: %v", err)
	}

	// When
	err := validateDockerfileTarget(path, platform.PlatformLinuxARM64, "amd64-only")

	// Then
	var mismatch *platform.MismatchError
	if !errors.As(err, &mismatch) || mismatch.Actual != platform.PlatformLinuxAMD64 || mismatch.Expected != platform.PlatformLinuxARM64 {
		t.Fatalf("amd64-only recipe accepted: %T %v", err, err)
	}
}

func TestValidateDockerfileTarget_allows_nonfinal_cross_build_stage(t *testing.T) {
	// Given
	path := filepath.Join(t.TempDir(), "Dockerfile")
	body := "FROM --platform=linux/amd64 example.test/toolchain AS builder\nFROM --platform=$TARGETPLATFORM alpine:3.21\nCOPY --from=builder /native-output /app\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write Dockerfile: %v", err)
	}

	// When
	err := validateDockerfileTarget(path, platform.PlatformLinuxARM64, "cross-build")

	// Then
	if err != nil {
		t.Fatalf("compatible native final stage was rejected because of nonfinal cross-build stage: %v", err)
	}
}

func TestResolve_prefers_prepared_immutable_id_for_build_recipe(t *testing.T) {
	// Given
	commands := filepath.Join(t.TempDir(), "commands")
	docker := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
printf '%%s\n' "$*" >> %q
if [ "$1" = "image" ] && [ "$2" = "inspect" ] && [ "$3" = %q ]; then
  printf '{"ID":%q,"Os":"linux","Architecture":"arm64","RepoDigests":[]}'
  exit 0
fi
echo 'No such image' >&2
exit 1
`, commands, platformImageID, platformImageID))
	resolver, err := newLocalDockerImageResolver(docker)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	input := imageresolver.ResolveInput{
		CaseID:                      "prepared-build",
		PreparedImageID:             platformImageID,
		ExpectedResolvedImageDigest: platformImageID,
		TargetPlatform:              platform.PlatformLinuxARM64,
		ImageBuild:                  &runbundle.CaseImageBuild{},
	}

	// When
	resolved, err := resolver.Resolve(context.Background(), input)

	// Then
	if err != nil || resolved != platformImageID {
		t.Fatalf("prepared immutable image not reused: resolved=%q err=%v", resolved, err)
	}
	body, err := os.ReadFile(commands)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "build ") {
		t.Fatalf("prepared immutable image was rebuilt: %s", body)
	}
}

func TestResolve_rejects_prepared_image_that_contradicts_expected_digest(t *testing.T) {
	// Given
	actualID := "sha256:" + strings.Repeat("a", 64)
	expectedDigest := "example.test/repo@sha256:" + strings.Repeat("b", 64)
	actualDigest := "example.test/repo@sha256:" + strings.Repeat("c", 64)
	docker := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
if [ "$1" = "image" ] && [ "$2" = "inspect" ] && [ "$3" = %q ]; then
  printf '{"ID":%q,"Os":"linux","Architecture":"arm64","RepoDigests":[%q]}'
  exit 0
fi
echo 'No such image' >&2
exit 1
`, actualID, actualID, actualDigest))
	resolver, err := newLocalDockerImageResolver(docker)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	input := imageresolver.ResolveInput{
		CaseID:                      "digest-conflict",
		Image:                       expectedDigest,
		PreparedImageID:             actualID,
		ExpectedResolvedImageDigest: expectedDigest,
		TargetPlatform:              platform.PlatformLinuxARM64,
	}

	// When
	resolved, err := resolver.Resolve(context.Background(), input)

	// Then
	var mismatch *imageresolver.ImageIdentityMismatchError
	if resolved != "" || !errors.As(err, &mismatch) || !errors.Is(err, imageresolver.ErrImageIdentityMismatch) {
		t.Fatalf("contradicting prepared image was accepted: resolved=%q err=%T %v", resolved, err, err)
	}
	if mismatch.Expected != expectedDigest || mismatch.ActualID != actualID || len(mismatch.ActualRepoDigests) != 1 || mismatch.ActualRepoDigests[0] != actualDigest {
		t.Fatalf("typed mismatch omitted identity evidence: %+v", mismatch)
	}
}

func TestResolve_rejects_unavailable_prepared_ID_replaced_by_distinct_expected_image(t *testing.T) {
	// Given
	preparedID := "sha256:" + strings.Repeat("a", 64)
	resolvedID := "sha256:" + strings.Repeat("d", 64)
	expected := "example.test/repo@sha256:" + strings.Repeat("c", 64)
	docker := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
if [ "$1" = "image" ] && [ "$2" = "inspect" ] && [ "$3" = %q ]; then
  printf '{"ID":%q,"Os":"linux","Architecture":"arm64","RepoDigests":[%q]}'
  exit 0
fi
echo 'No such image' >&2
exit 1
`, expected, resolvedID, expected))
	resolver, err := newLocalDockerImageResolver(docker)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	input := imageresolver.ResolveInput{
		CaseID:                      "unavailable-prepared",
		Image:                       expected,
		PreparedImageID:             preparedID,
		ExpectedResolvedImageDigest: expected,
		TargetPlatform:              platform.PlatformLinuxARM64,
	}

	// When
	resolved, err := resolver.Resolve(context.Background(), input)

	// Then
	var mismatch *imageresolver.ImageIdentityMismatchError
	if resolved != "" || !errors.As(err, &mismatch) || !errors.Is(err, imageresolver.ErrImageIdentityMismatch) {
		t.Fatalf("unavailable prepared ID was replaced by a distinct expected image: resolved=%q err=%T %v", resolved, err, err)
	}
}

func TestResolve_accepts_recovered_image_with_declared_prepared_ID(t *testing.T) {
	// Given
	preparedID := "sha256:" + strings.Repeat("a", 64)
	expected := "example.test/repo@sha256:" + strings.Repeat("c", 64)
	docker := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
if [ "$1" = "image" ] && [ "$2" = "inspect" ] && [ "$3" = %q ]; then
  printf '{"ID":%q,"Os":"linux","Architecture":"arm64","RepoDigests":[%q]}'
  exit 0
fi
echo 'No such image' >&2
exit 1
`, expected, preparedID, expected))
	resolver, err := newLocalDockerImageResolver(docker)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	input := imageresolver.ResolveInput{
		CaseID:                      "recovered-prepared",
		Image:                       expected,
		PreparedImageID:             preparedID,
		ExpectedResolvedImageDigest: expected,
		TargetPlatform:              platform.PlatformLinuxARM64,
	}

	// When
	resolved, err := resolver.Resolve(context.Background(), input)

	// Then
	if err != nil || resolved != preparedID {
		t.Fatalf("same-ID image recovery was rejected: resolved=%q err=%v", resolved, err)
	}
}

func TestResolve_accepts_pinned_manifest_reference_that_inspects_to_prepared_child_ID(t *testing.T) {
	// Given
	docker := writeFakeDockerBinary(t, fmt.Sprintf(`#!/bin/sh
set -eu
if [ "$1" = "image" ] && [ "$2" = "inspect" ]; then
  case "$3" in
    %q|%q)
      printf '{"ID":%q,"Os":"linux","Architecture":"arm64","RepoDigests":[%q]}'
      exit 0
      ;;
  esac
fi
echo 'No such image' >&2
exit 1
`, platformImageID, platformIndexRef, platformImageID, platformChildRef))
	resolver, err := newLocalDockerImageResolver(docker)
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	input := imageresolver.ResolveInput{
		CaseID:                      "manifest-child",
		Image:                       platformIndexRef,
		PreparedImageID:             platformImageID,
		ExpectedResolvedImageDigest: platformIndexRef,
		TargetPlatform:              platform.PlatformLinuxARM64,
	}

	// When
	resolved, err := resolver.Resolve(context.Background(), input)

	// Then
	if err != nil || resolved != platformImageID {
		t.Fatalf("locally proven manifest-to-child identity was rejected: resolved=%q err=%v", resolved, err)
	}
}
