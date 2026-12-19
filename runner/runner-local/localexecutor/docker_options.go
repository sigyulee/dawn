package localexecutor

import (
	"context"
	"encoding/csv"
	"os"
	"os/exec"
	"strings"

	"dawn.local/dawn/runner/runner-core/platform"
)

type containerIdentity struct {
	RunID, InstanceID, Suite string
	Platform                 platform.Policy
}

func (e *Executor) dockerCommand(ctx context.Context, args []string) *exec.Cmd {
	if e.dockerContext != "" {
		args = append([]string{"--context", e.dockerContext}, args...)
	}
	cmd := exec.CommandContext(ctx, e.dockerBinary, args...)
	values := e.containerEnv(nil)
	cmd.Env = make([]string, 0, len(os.Environ())+len(values))
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if _, replaced := values[key]; !replaced {
			cmd.Env = append(cmd.Env, pair)
		}
	}
	for _, key := range sortedKeys(values) {
		cmd.Env = append(cmd.Env, key+"="+values[key])
	}
	return cmd
}

func (e *Executor) redact(text string) string {
	for key, value := range e.env {
		upper := strings.ToUpper(key)
		if value != "" && (strings.Contains(upper, "KEY") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "SECRET") || strings.Contains(upper, "PASSWORD")) {
			text = strings.ReplaceAll(text, value, "[redacted]")
		}
	}
	return text
}

func dockerBind(source, target string) string {
	var out strings.Builder
	w := csv.NewWriter(&out)
	if err := w.Write([]string{"type=bind", "source=" + source, "target=" + target}); err != nil {
		return ""
	}
	w.Flush()
	return strings.TrimSuffix(out.String(), "\n")
}

// outputTail bounds diagnostic memory while full output continues to stream to disk.
type outputTail struct {
	data  []byte
	limit int
}

func (b *outputTail) Write(p []byte) (int, error) {
	n := len(p)
	if b.limit <= 0 {
		return n, nil
	}
	if n >= b.limit {
		b.data = append(b.data[:0], p[n-b.limit:]...)
		return n, nil
	}
	if excess := len(b.data) + n - b.limit; excess > 0 {
		b.data = append(b.data[:0], b.data[excess:]...)
	}
	b.data = append(b.data, p...)
	return n, nil
}

func (b *outputTail) String() string { return string(b.data) }
