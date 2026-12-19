package localexecutor

import (
	"context"
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/imageresolver"
)

func verifyExpectedImageIdentity(ctx context.Context, docker dockerCommandRunner, input imageresolver.ResolveInput, actual imageIdentity) error {
	prepared := strings.TrimSpace(input.PreparedImageID)
	if prepared != "" && actual.ID != prepared {
		preparedIdentity, err := inspectImageIdentity(ctx, docker, prepared)
		if err == nil && preparedIdentity.ID != actual.ID {
			return imageIdentityMismatch(input, prepared, actual)
		}
		if err != nil {
			if !isDockerImageNotFound(err) {
				return fmt.Errorf("inspect prepared image identity %q for case %q: %w", prepared, input.CaseID, err)
			}
			return imageIdentityMismatch(input, prepared, actual)
		}
	}
	expected := strings.TrimSpace(input.ExpectedResolvedImageDigest)
	if expected == "" || imageIdentityContains(actual, expected) {
		return nil
	}
	expectedIdentity, err := inspectImageIdentity(ctx, docker, expected)
	if err == nil && expectedIdentity.ID == actual.ID {
		return nil
	}
	if err != nil && !isDockerImageNotFound(err) {
		return fmt.Errorf("inspect expected image identity %q for case %q: %w", expected, input.CaseID, err)
	}
	return imageIdentityMismatch(input, expected, actual)
}

func imageIdentityMismatch(input imageresolver.ResolveInput, expected string, actual imageIdentity) error {
	return &imageresolver.ImageIdentityMismatchError{
		CaseID:            input.CaseID,
		Reference:         strings.TrimSpace(input.PreparedImageID),
		Expected:          expected,
		ActualID:          actual.ID,
		ActualRepoDigests: append([]string(nil), actual.RepoDigests...),
	}
}

func imageIdentityContains(identity imageIdentity, expected string) bool {
	if strings.TrimSpace(identity.ID) == expected {
		return true
	}
	for _, digest := range identity.RepoDigests {
		if strings.TrimSpace(digest) == expected {
			return true
		}
	}
	return false
}
