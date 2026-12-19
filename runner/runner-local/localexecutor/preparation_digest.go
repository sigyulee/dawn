package localexecutor

import (
	"context"
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/platform"
)

func digestArchiveTag(reference string) (string, bool) {
	return digestArchiveTagForPlatform(reference, "")
}

func digestArchiveTagForPlatform(reference string, imagePlatform platform.Platform) (string, bool) {
	repository, digest, ok := strings.Cut(reference, "@sha256:")
	if !ok || repository == "" || len(digest) != 64 {
		return "", false
	}
	suffix := ""
	if imagePlatform != "" {
		suffix = "-" + strings.ReplaceAll(string(imagePlatform), "/", "-")
	}
	return repository + ":dawn-cache-" + digest + suffix, true
}

// A digest-only Docker export omits repository tags. Preserve a repository tag
// so loading the tar restores the original repository@digest association too.
func (p imagePreparer) archiveExportReference(ctx context.Context, reference string) (string, error) {
	tag, digest := digestArchiveTagForPlatform(reference, p.policy.Effective)
	if !digest {
		return reference, nil
	}
	exists, err := p.imageExists(ctx, tag)
	if err != nil {
		return "", err
	}
	if exists {
		expected, err := p.docker.runDocker(ctx, "image", "inspect", reference, "--format", "{{.Id}}")
		if err != nil {
			return "", err
		}
		actual, err := p.docker.runDocker(ctx, "image", "inspect", tag, "--format", "{{.Id}}")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(expected) != strings.TrimSpace(actual) {
			return "", fmt.Errorf("cache tag %q already refers to a different image", tag)
		}
		return tag, nil
	}
	if _, err := p.docker.runDocker(ctx, "tag", reference, tag); err != nil {
		return "", fmt.Errorf("tag digest for image archive: %w", err)
	}
	return tag, nil
}
