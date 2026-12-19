package localexecutor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

type preparedImage struct {
	Identity        imageIdentity
	DigestReference string
}

func (p imagePreparer) prepareOne(ctx context.Context, item runbundle.Case) (preparedImage, error) {
	input := resolveInputFromCase(item)
	input.TargetPlatform = p.policy.Effective
	reference := strings.TrimSpace(item.Image)
	if item.ImageBuild != nil {
		reference = buildTagFromBuildKey(imageresolver.BuildKey(input))
	}
	p.emit(ImageProgress{Stage: "inspect", CaseID: item.CaseID, Message: "Checking " + reference + " for " + string(p.policy.Effective)})
	identity, exists, err := p.inspectExpectedImage(ctx, item.CaseID, reference, "local cache")
	if err != nil {
		return preparedImage{}, err
	}
	if !exists {
		loaded, loadErr := p.loadArchive(ctx, item.CaseID, reference)
		if loadErr != nil {
			return preparedImage{}, loadErr
		}
		if loaded {
			identity, exists, err = p.inspectExpectedImage(ctx, item.CaseID, reference, "archive")
			if err != nil {
				return preparedImage{}, err
			}
		}
	}
	if item.ImageBuild != nil {
		if !exists {
			p.emit(ImageProgress{Stage: "build", CaseID: item.CaseID, Message: "Building " + reference + " for " + string(p.policy.Effective)})
		}
		resolved, resolveErr := p.docker.ResolveWithBuildLog(ctx, input, nil)
		if resolveErr != nil {
			if isPlatformUnavailableCause(resolveErr) {
				return preparedImage{}, p.unavailableError(item.CaseID, reference, "build", "", resolveErr)
			}
			return preparedImage{}, fmt.Errorf("prepare case %q build for %s: %w", item.CaseID, p.policy.Effective, resolveErr)
		}
		identity, err = inspectImageIdentity(ctx, p.docker, resolved)
		if err != nil {
			return preparedImage{}, fmt.Errorf("inspect built case %q image: %w", item.CaseID, err)
		}
		if err := p.requireExpectedPlatform(item.CaseID, reference, "build", identity); err != nil {
			return preparedImage{}, err
		}
	} else if !exists {
		if strings.HasPrefix(reference, "sha256:") {
			actual := platform.Platform("")
			if identity.ID != "" {
				actual, _ = identity.Platform()
			}
			return preparedImage{}, p.unavailableError(item.CaseID, reference, "local image", actual, nil)
		}
		p.emit(ImageProgress{Stage: "pull", CaseID: item.CaseID, Message: "Pulling " + reference + " for " + string(p.policy.Effective)})
		if _, pullErr := p.docker.runDocker(ctx, "pull", "--platform", string(p.policy.Effective), reference); pullErr != nil {
			if isPlatformUnavailableCause(pullErr) {
				return preparedImage{}, p.unavailableError(item.CaseID, reference, "pull", "", pullErr)
			}
			return preparedImage{}, fmt.Errorf("pull case %q image %q for %s: %w", item.CaseID, reference, p.policy.Effective, pullErr)
		}
		identity, err = inspectImageIdentity(ctx, p.docker, reference)
		if err != nil {
			return preparedImage{}, fmt.Errorf("inspect pulled case %q image: %w", item.CaseID, err)
		}
		if err := p.requireExpectedPlatform(item.CaseID, reference, "pull", identity); err != nil {
			return preparedImage{}, err
		}
	}
	if identity.ID == "" {
		return preparedImage{}, fmt.Errorf("case %q resolved an empty image identity", item.CaseID)
	}
	if err := p.saveArchive(ctx, item.CaseID, reference); err != nil {
		return preparedImage{}, err
	}
	return preparedImage{Identity: identity, DigestReference: identity.DigestReference(reference)}, nil
}

func (p imagePreparer) inspectExpectedImage(ctx context.Context, caseID, reference, source string) (imageIdentity, bool, error) {
	identity, err := inspectImageIdentity(ctx, p.docker, reference)
	if err != nil {
		if ctx.Err() != nil {
			return imageIdentity{}, false, ctx.Err()
		}
		if isDockerImageNotFound(err) {
			return imageIdentity{}, false, nil
		}
		return imageIdentity{}, false, fmt.Errorf("inspect case %q image: %w", caseID, err)
	}
	actual, err := identity.Platform()
	if err != nil {
		return imageIdentity{}, false, fmt.Errorf("inspect case %q platform: %w", caseID, err)
	}
	if actual != p.policy.Effective {
		if source == "archive" {
			return imageIdentity{}, false, p.unavailableError(caseID, reference, source, actual, nil)
		}
		return identity, false, nil
	}
	return identity, true, nil
}

func (p imagePreparer) imageExists(ctx context.Context, reference string) (bool, error) {
	_, err := inspectImageIdentity(ctx, p.docker, reference)
	if err == nil {
		return true, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if isDockerImageNotFound(err) {
		return false, nil
	}
	return false, err
}

func (p imagePreparer) requireExpectedPlatform(caseID, reference, source string, identity imageIdentity) error {
	actual, err := identity.Platform()
	if err != nil {
		return err
	}
	if actual == p.policy.Effective {
		return nil
	}
	return p.unavailableError(caseID, reference, source, actual, nil)
}

func (p imagePreparer) unavailableError(caseID, reference, operation string, actual platform.Platform, cause error) error {
	if p.policy.Mode == platform.ModeNative {
		return &platform.NativeUnavailableError{CaseID: caseID, Reference: reference, Required: p.policy.Effective, Actual: actual, Operation: operation, Cause: cause}
	}
	if cause != nil {
		return errors.Join(&platform.MismatchError{CaseID: caseID, Reference: reference, Expected: p.policy.Effective, Actual: actual, Source: operation}, cause)
	}
	return &platform.MismatchError{CaseID: caseID, Reference: reference, Expected: p.policy.Effective, Actual: actual, Source: operation}
}

func isPlatformUnavailableCause(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, platform.ErrPlatformMismatch) || errors.Is(err, platform.ErrNativeUnavailable) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{
		"no matching manifest for",
		"no match for platform in manifest",
		"does not match the specified platform",
		"requested platform is not supported",
	} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}
