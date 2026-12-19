package localexecutor

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/platform"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

type ImagePrepareConfig struct {
	DockerBinary   string
	DockerContext  string
	ScratchRoot    string
	ArchiveDir     string
	MaxConcurrency int
	TargetPlatform platform.Target
}

type ImagePreparationResult struct {
	Cases    []runbundle.Case
	Platform platform.Policy
}

type ImageProgress struct {
	Stage   string
	CaseID  string
	Message string
}

type imagePrepareDocker interface {
	runDocker(context.Context, ...string) (string, error)
	ResolveWithBuildLog(context.Context, imageresolver.ResolveInput, io.Writer) (string, error)
}

// PrepareImages warms image dependencies and verifies Docker with one disposable
// container. Build recipes remain intact for reproducible bundles and execution.
func PrepareImages(ctx context.Context, cfg ImagePrepareConfig, cases []runbundle.Case, emit func(ImageProgress)) ([]runbundle.Case, error) {
	result, err := PrepareImagesWithPolicy(ctx, cfg, cases, emit)
	return result.Cases, err
}

func PrepareImagesWithPolicy(ctx context.Context, cfg ImagePrepareConfig, cases []runbundle.Case, emit func(ImageProgress)) (ImagePreparationResult, error) {
	resolver, err := newLocalDockerImageResolver(cfg.DockerBinary)
	if err != nil {
		return ImagePreparationResult{}, err
	}
	resolver.dockerContext = strings.TrimSpace(cfg.DockerContext)
	resolver.scratchRoot = strings.TrimSpace(cfg.ScratchRoot)
	return prepareImagesWithPolicy(ctx, cfg, cases, emit, resolver)
}

type imagePrepareJob struct {
	item    runbundle.Case
	indexes []int
}

type imagePreparer struct {
	cfg    ImagePrepareConfig
	docker imagePrepareDocker
	emit   func(ImageProgress)
	policy platform.Policy
}

func prepareImages(ctx context.Context, cfg ImagePrepareConfig, cases []runbundle.Case, emit func(ImageProgress), docker imagePrepareDocker) ([]runbundle.Case, error) {
	result, err := prepareImagesWithPolicy(ctx, cfg, cases, emit, docker)
	return result.Cases, err
}

func prepareImagesWithPolicy(ctx context.Context, cfg ImagePrepareConfig, cases []runbundle.Case, emit func(ImageProgress), docker imagePrepareDocker) (ImagePreparationResult, error) {
	if err := ctx.Err(); err != nil {
		return ImagePreparationResult{}, err
	}
	if len(cases) == 0 {
		return ImagePreparationResult{}, fmt.Errorf("image preparation requires at least one case")
	}
	policy, err := resolveDockerPlatformPolicy(ctx, cfg.TargetPlatform, docker)
	if err != nil {
		return ImagePreparationResult{}, err
	}
	for _, dir := range []string{cfg.ScratchRoot, cfg.ArchiveDir} {
		if dir != "" {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return ImagePreparationResult{}, fmt.Errorf("create image preparation directory: %w", err)
			}
		}
	}
	jobs, err := groupImageJobs(cases, policy.Effective)
	if err != nil {
		return ImagePreparationResult{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var progressMu sync.Mutex
	p := imagePreparer{cfg: cfg, docker: docker, policy: policy, emit: func(progress ImageProgress) {
		if emit == nil {
			return
		}
		progressMu.Lock()
		defer progressMu.Unlock()
		emit(progress)
	}}
	queue := make(chan imagePrepareJob, len(jobs))
	for _, job := range jobs {
		queue <- job
	}
	close(queue)
	resolved := make([]preparedImage, len(cases))
	concurrency := cfg.MaxConcurrency
	if concurrency < 1 || concurrency > 2 {
		concurrency = 2
	}
	if concurrency > len(jobs) {
		concurrency = len(jobs)
	}
	var workers sync.WaitGroup
	var first sync.Once
	var firstErr error
	for i := 0; i < concurrency; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for job := range queue {
				if ctx.Err() != nil {
					return
				}
				image, err := p.prepareOne(ctx, job.item)
				if err != nil {
					if ctx.Err() != nil {
						err = ctx.Err()
					}
					first.Do(func() { firstErr = err; cancel() })
					p.emit(ImageProgress{Stage: "error", CaseID: job.item.CaseID, Message: boundedPreparationMessage(err.Error())})
					return
				}
				for _, index := range job.indexes {
					resolved[index] = image
				}
			}
		}()
	}
	workers.Wait()
	if firstErr != nil {
		return ImagePreparationResult{}, firstErr
	}
	if err := ctx.Err(); err != nil {
		return ImagePreparationResult{}, err
	}
	p.emit(ImageProgress{Stage: "smoke", CaseID: cases[0].CaseID, Message: "Verifying Docker container startup"})
	if _, err := docker.runDocker(ctx, "run", "--rm", "--platform", string(policy.Effective), "--pull", "never", "--entrypoint", "/bin/sh", resolved[0].Identity.ID, "-c", "true"); err != nil {
		if ctx.Err() != nil {
			return ImagePreparationResult{}, ctx.Err()
		}
		p.emit(ImageProgress{Stage: "error", CaseID: cases[0].CaseID, Message: boundedPreparationMessage(err.Error())})
		return ImagePreparationResult{}, fmt.Errorf("Docker startup check for %q: %w", cases[0].CaseID, err)
	}
	out := append([]runbundle.Case(nil), cases...)
	for i := range out {
		out[i].PreparedImageID = resolved[i].Identity.ID
		out[i].ResolvedImageDigest = resolved[i].DigestReference
		out[i].TargetPlatform = policy.Requested
		out[i].ImagePlatform = policy.Effective
	}
	p.emit(ImageProgress{Stage: "ready", Message: fmt.Sprintf("Images %d · Cases %d", len(jobs), len(cases))})
	return ImagePreparationResult{Cases: out, Platform: policy}, nil
}

func groupImageJobs(cases []runbundle.Case, effectivePlatform platform.Platform) ([]imagePrepareJob, error) {
	jobs := make([]imagePrepareJob, 0, len(cases))
	byKey := make(map[string]int)
	for index, item := range cases {
		key := "image:" + strings.TrimSpace(item.Image) + ":platform=" + string(effectivePlatform)
		if item.ImageBuild != nil {
			if strings.TrimSpace(item.Image) != "" {
				return nil, fmt.Errorf("case %q must choose image or image_build", item.CaseID)
			}
			input := resolveInputFromCase(item)
			input.TargetPlatform = effectivePlatform
			key = "build:" + imageresolver.BuildKey(input)
		} else if strings.TrimSpace(item.Image) == "" {
			return nil, fmt.Errorf("case %q has no image", item.CaseID)
		}
		if existing, ok := byKey[key]; ok {
			jobs[existing].indexes = append(jobs[existing].indexes, index)
			continue
		}
		byKey[key] = len(jobs)
		jobs = append(jobs, imagePrepareJob{item: item, indexes: []int{index}})
	}
	return jobs, nil
}

func boundedPreparationMessage(message string) string {
	const maxRunes = 1024
	text := []rune(message)
	if len(text) > maxRunes {
		return string(text[:maxRunes]) + "…"
	}
	return message
}
