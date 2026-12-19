package localexecutor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"dawn.local/dawn/runner/runner-core/imageresolver"
	"dawn.local/dawn/runner/runner-core/runbundle"
)

type preparationDockerFake struct {
	mu         sync.Mutex
	images     map[string]bool
	imageIDs   map[string]string
	platforms  map[string]string
	daemonRaw  string
	calls      [][]string
	pull       func(context.Context, string) error
	loadImage  string
	saveError  error
	smokeError error
	builds     int
}

func (f *preparationDockerFake) runDocker(ctx context.Context, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	f.mu.Unlock()
	switch args[0] {
	case "info":
		if f.daemonRaw != "" {
			return f.daemonRaw, nil
		}
		return "linux/aarch64", nil
	case "image":
		f.mu.Lock()
		exists := f.images[args[2]]
		imageID := f.imageIDs[args[2]]
		imagePlatform := f.platforms[args[2]]
		f.mu.Unlock()
		if !exists {
			return "", fmt.Errorf("No such image: %s", args[2])
		}
		if imageID == "" {
			imageID = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
		}
		if len(args) > 4 && args[4] == imageIdentityFormat {
			if imagePlatform == "" {
				imagePlatform = "linux/arm64"
			}
			osName, architecture, _ := strings.Cut(imagePlatform, "/")
			body, err := json.Marshal(imageIdentity{
				ID:           imageID,
				OS:           osName,
				Architecture: architecture,
				RepoDigests:  []string{args[2]},
			})
			return string(body), err
		}
		return imageID, nil
	case "pull":
		reference := args[len(args)-1]
		if f.pull != nil {
			if err := f.pull(ctx, reference); err != nil {
				return "", err
			}
		}
		f.mu.Lock()
		f.images[reference] = true
		f.mu.Unlock()
		return "pulled", nil
	case "run":
		return "", f.smokeError
	case "tag":
		f.mu.Lock()
		f.images[args[2]] = true
		f.mu.Unlock()
		return "", nil
	case "load":
		f.mu.Lock()
		if f.loadImage != "" {
			f.images[f.loadImage] = true
		}
		f.mu.Unlock()
		return "", nil
	case "save":
		if err := os.WriteFile(args[2], []byte("fake docker archive"), 0o600); err != nil {
			return "", err
		}
		return "", f.saveError
	default:
		return "", fmt.Errorf("unexpected docker args %v", args)
	}
}

func (f *preparationDockerFake) ResolveWithBuildLog(_ context.Context, input imageresolver.ResolveInput, _ io.Writer) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.builds++
	tag := buildTagFromBuildKey(imageresolver.BuildKey(input))
	f.images[tag] = true
	imageID := "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	f.images[imageID] = true
	if f.platforms == nil {
		f.platforms = map[string]string{}
	}
	f.platforms[tag] = string(input.TargetPlatform)
	f.platforms[imageID] = string(input.TargetPlatform)
	return imageID, nil
}

func TestPrepareImagesDeduplicatesAndRunsOneSmoke(t *testing.T) {
	// Given
	docker := &preparationDockerFake{images: map[string]bool{}}
	cases := []runbundle.Case{{CaseID: "one", Image: "example:v1", SuiteName: "alpha"}, {CaseID: "two", Image: "example:v1", SuiteName: "beta"}}
	// When
	got, err := prepareImages(context.Background(), ImagePrepareConfig{}, cases, nil, docker)
	// Then
	if err != nil {
		t.Fatal(err)
	}
	pulls, smokes := 0, 0
	for _, call := range docker.calls {
		if call[0] == "pull" {
			pulls++
		}
		if call[0] == "run" {
			smokes++
			if strings.Join(call, " ") != "run --rm --platform linux/arm64 --pull never --entrypoint /bin/sh sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd -c true" {
				t.Fatalf("unsafe smoke args %v", call)
			}
		}
	}
	if pulls != 1 || smokes != 1 || len(got) != 2 || got[1].SuiteName != "beta" {
		t.Fatalf("pulls=%d smokes=%d cases=%+v", pulls, smokes, got)
	}
}
