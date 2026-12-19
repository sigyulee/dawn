package localexecutor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ReplaceFrom publishes only a successful complete snapshot. Capture runs without
// the log mutex so long subprocesses cannot stall unrelated control-log writers.
func (l *executionLogs) ReplaceFrom(role string, capture func(io.Writer) error, allowEmpty bool) error {
	role = strings.TrimSpace(role)
	if isStructuredExecutionLogRole(role) {
		return fmt.Errorf("execution log role %q requires structured records; raw replace is not allowed", role)
	}
	l.mu.Lock()
	path, err := l.pathForRoleLocked(role)
	l.mu.Unlock()
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".capture-*")
	if err != nil {
		return fmt.Errorf("stage execution log: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0644); err != nil {
		return err
	}
	if err := capture(file); err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !allowEmpty && info.Size() == 0 {
		return nil
	}
	if err := file.Close(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if previous := l.files[role]; previous != nil {
		delete(l.files, role)
		if err := previous.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			return err
		}
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("publish execution log: %w", err)
	}
	return nil
}

// AppendFrom stages one bounded delta and appends it only after the remote
// capture completes successfully. It never recopies the existing local log.
func (l *executionLogs) AppendFrom(role string, capture func(io.Writer) error) error {
	role = strings.TrimSpace(role)
	if isStructuredExecutionLogRole(role) {
		return fmt.Errorf("execution log role %q requires structured records; raw append is not allowed", role)
	}
	l.mu.Lock()
	path, err := l.pathForRoleLocked(role)
	l.mu.Unlock()
	if err != nil {
		return err
	}
	staged, err := os.CreateTemp(filepath.Dir(path), ".capture-delta-*")
	if err != nil {
		return fmt.Errorf("stage execution log delta: %w", err)
	}
	defer os.Remove(staged.Name())
	defer staged.Close()
	if err := capture(staged); err != nil {
		return err
	}
	info, err := staged.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return nil
	}
	if _, err := staged.Seek(0, io.SeekStart); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	destination, err := l.openLocked(role)
	if err != nil {
		return err
	}
	if _, err := io.Copy(destination, staged); err != nil {
		return fmt.Errorf("append execution log delta: %w", err)
	}
	return destination.Sync()
}

func (e *Executor) streamDockerSnapshot(ctx context.Context, output io.Writer, args ...string) error {
	command := e.dockerCommand(ctx, args)
	command.Stdout = output
	diagnostics := outputTail{limit: 64 << 10}
	command.Stderr = &diagnostics
	command.WaitDelay = 250 * time.Millisecond
	if err := command.Run(); err != nil {
		return fmt.Errorf("docker log capture failed: %w\nstderr:\n%s", errors.Join(err, ctx.Err()), e.redact(diagnostics.String()))
	}
	return nil
}
