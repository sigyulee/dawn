package imageresolver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

var (
	ErrImageBuildUnsupported = errors.New("image build is not supported by this runner")
	ErrInvalidBuildSpec      = errors.New("invalid image build specification")
	ErrImageIdentityMismatch = errors.New("resolved image identity mismatch")
)

type ResolveInput struct {
	CaseID                      string
	Image                       string
	PreparedImageID             string
	ExpectedResolvedImageDigest string
	ImageBuild                  *runbundle.CaseImageBuild
	TargetPlatform              platform.Platform
}

type ImageIdentityMismatchError struct {
	CaseID            string
	Reference         string
	Expected          string
	ActualID          string
	ActualRepoDigests []string
}

func (e *ImageIdentityMismatchError) Error() string {
	return fmt.Sprintf("image %q for case %q resolved to ID %q with repo digests %v, expected %q", e.Reference, e.CaseID, e.ActualID, e.ActualRepoDigests, e.Expected)
}

func (e *ImageIdentityMismatchError) Is(target error) bool {
	return target == ErrImageIdentityMismatch
}

type Resolver interface {
	Resolve(ctx context.Context, in ResolveInput) (string, error)
}

type Cleaner interface {
	Cleanup(ctx context.Context, in ResolveInput, resolvedImage string) error
}

func BuildKey(in ResolveInput) string {
	if in.ImageBuild == nil {
		return ""
	}
	dockerfile := strings.TrimSpace(in.ImageBuild.DockerfileRelPath)
	if dockerfile == "" {
		dockerfile = "Dockerfile"
	}
	key := in.ImageBuild.Context.ArchiveTGZSHA256 + ":" + dockerfile
	if in.TargetPlatform != "" {
		key += ":platform=" + string(in.TargetPlatform)
	}
	return key
}
