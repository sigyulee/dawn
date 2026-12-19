package localexecutor

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/testassets"
)

func (r *localDockerImageResolver) resolveForPlatform(ctx context.Context, input imageresolver.ResolveInput, buildLog io.Writer) (string, error) {
	target := input.TargetPlatform
	if preparedID := strings.TrimSpace(input.PreparedImageID); preparedID != "" {
		identity, err := inspectImageIdentity(ctx, r, preparedID)
		if err == nil {
			actual, platformErr := identity.Platform()
			if platformErr != nil {
				return "", platformErr
			}
			if actual == target {
				if err := verifyExpectedImageIdentity(ctx, r, input, identity); err != nil {
					return "", err
				}
				return identity.ID, nil
			}
		} else if !isDockerImageNotFound(err) {
			return "", fmt.Errorf("inspect prepared case %q image %q: %w", input.CaseID, preparedID, err)
		}
	}
	if input.ImageBuild == nil {
		return r.resolvePreparedOrLocalImage(ctx, input, target)
	}
	buildKey := strings.TrimSpace(imageresolver.BuildKey(input))
	if buildKey == "" {
		return "", fmt.Errorf("%w: case %q has empty build key", imageresolver.ErrInvalidBuildSpec, input.CaseID)
	}
	return r.doSingleflight(ctx, buildKey, func() (string, error) {
		return r.buildForPlatform(ctx, input, buildKey, target, buildLog)
	})
}

func (r *localDockerImageResolver) resolvePreparedOrLocalImage(ctx context.Context, input imageresolver.ResolveInput, target platform.Platform) (string, error) {
	candidates := []string{strings.TrimSpace(input.PreparedImageID), strings.TrimSpace(input.Image)}
	var actual platform.Platform
	for _, reference := range candidates {
		if reference == "" {
			continue
		}
		identity, err := inspectImageIdentity(ctx, r, reference)
		if err != nil {
			if isDockerImageNotFound(err) {
				continue
			}
			return "", fmt.Errorf("inspect case %q image %q: %w", input.CaseID, reference, err)
		}
		actual, err = identity.Platform()
		if err != nil {
			return "", err
		}
		if actual == target {
			if err := verifyExpectedImageIdentity(ctx, r, input, identity); err != nil {
				return "", err
			}
			return identity.ID, nil
		}
	}
	return "", &platform.MismatchError{CaseID: input.CaseID, Reference: input.Image, Expected: target, Actual: actual, Source: "runtime cache"}
}

func (r *localDockerImageResolver) buildForPlatform(ctx context.Context, input imageresolver.ResolveInput, buildKey string, target platform.Platform, buildLog io.Writer) (string, error) {
	tag := buildTagFromBuildKey(buildKey)
	if identity, err := inspectImageIdentity(ctx, r, tag); err == nil {
		actual, platformErr := identity.Platform()
		if platformErr != nil {
			return "", platformErr
		}
		if actual == target {
			if err := verifyExpectedImageIdentity(ctx, r, input, identity); err != nil {
				return "", err
			}
			return identity.ID, nil
		}
	} else if !isDockerImageNotFound(err) {
		return "", err
	}
	tempDir, err := os.MkdirTemp(r.scratchRoot, "dawn-image-build-*")
	if err != nil {
		return "", fmt.Errorf("create image build dir: %w", err)
	}
	defer os.RemoveAll(tempDir)
	if err := testassets.Materialize(input.ImageBuild.Context, tempDir, maxTestAssetsArchiveByte); err != nil {
		return "", fmt.Errorf("%w: case %q invalid build context: %v", imageresolver.ErrInvalidBuildSpec, input.CaseID, err)
	}
	dockerfileRel := strings.TrimSpace(input.ImageBuild.DockerfileRelPath)
	if dockerfileRel == "" {
		return "", fmt.Errorf("%w: case %q missing dockerfile_rel_path", imageresolver.ErrInvalidBuildSpec, input.CaseID)
	}
	dockerfilePath := filepath.Join(tempDir, filepath.FromSlash(dockerfileRel))
	if err := validateDockerfileTarget(dockerfilePath, target, input.CaseID); err != nil {
		return "", err
	}
	if _, err := r.runDockerWithWriter(ctx, buildLog, "build", "--platform", string(target), "-t", tag, "-f", dockerfilePath, tempDir); err != nil {
		return "", fmt.Errorf("build case %q image for %s: %w", input.CaseID, target, err)
	}
	identity, err := inspectImageIdentity(ctx, r, tag)
	if err != nil {
		return "", fmt.Errorf("inspect built case %q image: %w", input.CaseID, err)
	}
	actual, err := identity.Platform()
	if err != nil {
		return "", err
	}
	if actual != target {
		return "", &platform.MismatchError{CaseID: input.CaseID, Reference: tag, Expected: target, Actual: actual, Source: "built"}
	}
	if err := verifyExpectedImageIdentity(ctx, r, input, identity); err != nil {
		return "", err
	}
	return identity.ID, nil
}

func validateDockerfileTarget(path string, target platform.Platform, caseID string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("%w: case %q missing Dockerfile: %v", imageresolver.ErrInvalidBuildSpec, caseID, err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(io.LimitReader(file, 1<<20))
	var finalStageMismatch error
	for scanner.Scan() {
		line := strings.ToLower(strings.TrimSpace(scanner.Text()))
		if !strings.HasPrefix(line, "from ") {
			continue
		}
		finalStageMismatch = nil
		for _, field := range strings.Fields(line) {
			if !strings.HasPrefix(field, "--platform=") {
				continue
			}
			declaredRaw := strings.TrimPrefix(field, "--platform=")
			if strings.HasPrefix(declaredRaw, "$") {
				continue
			}
			declared, parseErr := platform.Parse(declaredRaw)
			if parseErr != nil {
				return fmt.Errorf("%w: case %q Dockerfile final stage platform: %v", imageresolver.ErrInvalidBuildSpec, caseID, parseErr)
			}
			if declared != target {
				finalStageMismatch = &platform.MismatchError{CaseID: caseID, Reference: path, Expected: target, Actual: declared, Source: "Dockerfile final FROM"}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read case %q Dockerfile: %w", caseID, err)
	}
	return finalStageMismatch
}
