package app

import (
	"context"
	"errors"
	"fmt"

	"dawn.local/dawn/runner/runner-core/runnerapi"
	"dawn.local/dawn/runner/runner-local/localrunner"
)

func shutdownLocalRunner(ctx context.Context, service runnerapi.Service, runID string) error {
	lifecycle, ok := service.(localrunner.Lifecycle)
	if !ok {
		return nil
	}
	if err := lifecycle.Shutdown(ctx); err != nil {
		return fmt.Errorf("local runner cleanup: %w", err)
	}
	snapshot, err := service.GetRunSnapshot(ctx, runID, runnerapi.SnapshotOptions{IncludeInstanceResults: true})
	if err != nil {
		return fmt.Errorf("read cleanup result: %w", err)
	}
	var failures []error
	for _, instance := range snapshot.Instances {
		if instance.Result == nil {
			continue
		}
		if detail, ok := instance.Result.ErrorDetails["container_cleanup_error"].(string); ok && detail != "" {
			failures = append(failures, fmt.Errorf("container cleanup incomplete for %s: %s", instance.Instance.InstanceID, detail))
		}
	}
	return errors.Join(failures...)
}
