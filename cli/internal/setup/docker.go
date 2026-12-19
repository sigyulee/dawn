package setup

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"dawn.local/dawn/cli/internal/wizard"
	"github.com/charmbracelet/x/ansi"
)

func progressReporter(emit func(wizard.Progress), secret string) func(string, string) {
	return func(stage, message string) {
		if emit == nil {
			return
		}
		text := ansi.Strip(message)
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
		text = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, text)
		emit(wizard.Progress{Stage: stage, Message: ansi.Truncate(text, 400, "…")})
	}
}

type limitedOutput struct{ value []byte }

func (b *limitedOutput) Write(data []byte) (int, error) {
	count := len(data)
	if remaining := 4096 - len(b.value); remaining > 0 {
		b.value = append(b.value, data[:min(len(data), remaining)]...)
	}
	return count, nil
}

func (s *Session) probeDocker(ctx context.Context, basics wizard.Basics, report func(string, string)) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := []string{}
	if basics.DockerContext != "" {
		args = append(args, "--context", basics.DockerContext)
	}
	args = append(args, "info", "--format", "{{.ServerVersion}}\n{{.DockerRootDir}}")
	command := exec.CommandContext(ctx, s.config.DockerBinary, args...)
	var output limitedOutput
	command.Stdout = &output
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("Docker daemon check: %w", ctx.Err())
		}
		return fmt.Errorf("Docker daemon is unavailable in the selected context; start Docker and retry: %w", err)
	}
	parts := strings.SplitN(strings.TrimSpace(string(output.value)), "\n", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return fmt.Errorf("Docker returned incomplete server information")
	}
	report("Docker", "Server "+parts[0]+" · daemon storage "+parts[1])
	return nil
}
