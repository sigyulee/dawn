package localexecutor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/platform"
)

const imageIdentityFormat = `{"ID":{{json .Id}},"Os":{{json .Os}},"Architecture":{{json .Architecture}},"RepoDigests":{{json .RepoDigests}}}`

type dockerCommandRunner interface {
	runDocker(context.Context, ...string) (string, error)
}

type DockerPlatformConfig struct {
	DockerBinary   string
	DockerContext  string
	TargetPlatform platform.Target
}

type imageIdentity struct {
	ID           string   `json:"ID"`
	OS           string   `json:"Os"`
	Architecture string   `json:"Architecture"`
	RepoDigests  []string `json:"RepoDigests"`
}

func ResolveDockerPlatformPolicy(ctx context.Context, cfg DockerPlatformConfig) (platform.Policy, error) {
	docker, err := newLocalDockerImageResolver(cfg.DockerBinary)
	if err != nil {
		return platform.Policy{}, err
	}
	docker.dockerContext = strings.TrimSpace(cfg.DockerContext)
	return resolveDockerPlatformPolicy(ctx, cfg.TargetPlatform, docker)
}

func resolveDockerPlatformPolicy(ctx context.Context, target platform.Target, docker dockerCommandRunner) (platform.Policy, error) {
	raw, err := docker.runDocker(ctx, "info", "--format", "{{.OSType}}/{{.Architecture}}")
	if err != nil {
		return platform.Policy{}, fmt.Errorf("inspect selected Docker daemon platform: %w", err)
	}
	policy, err := platform.Resolve(target, raw)
	if err != nil {
		return platform.Policy{}, err
	}
	return policy, nil
}

func mergeTargetPlatform(configTarget, bundleTarget platform.Target) (platform.Target, error) {
	configured, err := platform.ParseTarget(string(configTarget))
	if err != nil {
		return "", fmt.Errorf("parse executor target platform: %w", err)
	}
	bundled, err := platform.ParseTarget(string(bundleTarget))
	if err != nil {
		return "", fmt.Errorf("parse run target platform: %w", err)
	}
	if configured == platform.TargetAuto {
		return bundled, nil
	}
	if bundled == platform.TargetAuto || bundled == configured {
		return configured, nil
	}
	return "", fmt.Errorf("executor target platform %q conflicts with run target platform %q", configured, bundled)
}

func inspectImageIdentity(ctx context.Context, docker dockerCommandRunner, reference string) (imageIdentity, error) {
	raw, err := docker.runDocker(ctx, "image", "inspect", strings.TrimSpace(reference), "--format", imageIdentityFormat)
	if err != nil {
		return imageIdentity{}, err
	}
	var identity imageIdentity
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &identity); err != nil {
		return imageIdentity{}, fmt.Errorf("decode image identity for %q: %w", reference, err)
	}
	identity.ID = strings.TrimSpace(identity.ID)
	if !isSHA256Reference(identity.ID) {
		return imageIdentity{}, fmt.Errorf("image %q returned invalid immutable ID %q", reference, identity.ID)
	}
	return identity, nil
}

func (identity imageIdentity) Platform() (platform.Platform, error) {
	return platform.Parse(strings.TrimSpace(identity.OS) + "/" + strings.TrimSpace(identity.Architecture))
}

func (identity imageIdentity) DigestReference(reference string) string {
	repository := imageRepository(strings.TrimSpace(reference))
	for _, digest := range identity.RepoDigests {
		trimmed := strings.TrimSpace(digest)
		if strings.HasPrefix(trimmed, repository+"@sha256:") {
			return trimmed
		}
	}
	for _, digest := range identity.RepoDigests {
		if isSHA256Reference(strings.TrimSpace(digest)) {
			return strings.TrimSpace(digest)
		}
	}
	return identity.ID
}

func isSHA256Reference(reference string) bool {
	trimmed := strings.TrimSpace(reference)
	digest := trimmed
	if index := strings.LastIndex(trimmed, "@sha256:"); index >= 0 {
		digest = trimmed[index+1:]
	}
	return strings.HasPrefix(digest, "sha256:") && len(strings.TrimPrefix(digest, "sha256:")) == 64
}
