package localexecutor

import (
	"context"
	"errors"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/runbundle"
)

func TestPrepareImagesCapsConcurrentPullsAtTwo(t *testing.T) {
	// Given
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	entered := make(chan string, 3)
	release := make(chan struct{})
	docker := &preparationDockerFake{images: map[string]bool{}, pull: func(ctx context.Context, image string) error {
		entered <- image
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return nil
		}
	}}
	done := make(chan error, 1)
	// When
	go func() {
		_, err := prepareImages(ctx, ImagePrepareConfig{MaxConcurrency: 9}, []runbundle.Case{{CaseID: "a", Image: "a"}, {CaseID: "b", Image: "b"}, {CaseID: "c", Image: "c"}}, nil, docker)
		done <- err
	}()
	// Then
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("two workers did not start")
		}
	}
	select {
	case image := <-entered:
		t.Fatalf("third pull started before capacity freed: %s", image)
	default:
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("workers did not finish")
	}
}

func TestPrepareImagesFailureCancelsAndJoinsOtherWorker(t *testing.T) {
	// Given
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	blocked := make(chan struct{})
	joined := make(chan struct{})
	failure := errors.New("pull refused")
	docker := &preparationDockerFake{images: map[string]bool{}, pull: func(ctx context.Context, image string) error {
		if image == "fail" {
			select {
			case <-blocked:
				return failure
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		close(blocked)
		<-ctx.Done()
		close(joined)
		return ctx.Err()
	}}
	// When
	_, err := prepareImages(ctx, ImagePrepareConfig{}, []runbundle.Case{{Image: "fail"}, {Image: "blocked"}}, nil, docker)
	// Then
	if !errors.Is(err, failure) {
		t.Fatalf("error = %v", err)
	}
	select {
	case <-joined:
	default:
		t.Fatal("preparation returned with worker alive")
	}
}

func TestPrepareImagesCallerCancellationReturnsContextError(t *testing.T) {
	// Given
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	docker := &preparationDockerFake{images: map[string]bool{}, pull: func(ctx context.Context, _ string) error { cancel(); <-ctx.Done(); return errors.New("process killed") }}
	// When
	_, err := prepareImages(ctx, ImagePrepareConfig{}, []runbundle.Case{{Image: "cancel"}}, nil, docker)
	// Then
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
}
