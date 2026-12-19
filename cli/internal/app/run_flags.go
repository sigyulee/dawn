package app

import (
	"fmt"
	"strings"
)

type envFlag struct {
	items map[string]string
}

func (e *envFlag) String() string {
	if e == nil || len(e.items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(e.items))
	for k := range e.items {
		parts = append(parts, k+"=[redacted]")
	}
	return strings.Join(parts, ",")
}

func (e *envFlag) Set(value string) error {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return fmt.Errorf("env value must be KEY=VALUE")
	}
	parts := strings.SplitN(raw, "=", 2)
	if len(parts) != 2 {
		return fmt.Errorf("env value must be KEY=VALUE")
	}
	key := strings.TrimSpace(parts[0])
	if key == "" {
		return fmt.Errorf("env key must not be empty")
	}
	if e.items == nil {
		e.items = map[string]string{}
	}
	e.items[key] = parts[1]
	return nil
}

func (e *envFlag) Clone() map[string]string {
	if len(e.items) == 0 {
		return nil
	}
	out := make(map[string]string, len(e.items))
	for k, v := range e.items {
		out[k] = v
	}
	return out
}

type bindFlag struct {
	items map[string]string
}

func (b *bindFlag) String() string {
	if b == nil || len(b.items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(b.items))
	for host, container := range b.items {
		parts = append(parts, host+"="+container)
	}
	return strings.Join(parts, ",")
}

func (b *bindFlag) Set(value string) error {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return fmt.Errorf("bind value must be HOST_PATH=CONTAINER_PATH")
	}
	parts := strings.SplitN(raw, "=", 2)
	if len(parts) != 2 {
		return fmt.Errorf("bind value %q must be HOST_PATH=CONTAINER_PATH", value)
	}
	hostPath := strings.TrimSpace(parts[0])
	containerPath := strings.TrimSpace(parts[1])
	if hostPath == "" || containerPath == "" {
		return fmt.Errorf("bind value %q must not contain empty paths", value)
	}
	if b.items == nil {
		b.items = map[string]string{}
	}
	b.items[hostPath] = containerPath
	return nil
}

func (b *bindFlag) Clone() map[string]string {
	if len(b.items) == 0 {
		return nil
	}
	out := make(map[string]string, len(b.items))
	for host, container := range b.items {
		out[host] = container
	}
	return out
}

type suiteFlag []string

func (s *suiteFlag) String() string { return strings.Join(*s, ", ") }
func (s *suiteFlag) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("--suite must not be empty")
	}
	*s = append(*s, value)
	return nil
}

type singleValueFlag struct {
	name  string
	value string
	set   bool
}

func (f *singleValueFlag) String() string { return f.value }

func (f *singleValueFlag) Set(value string) error {
	if f.set {
		return fmt.Errorf("--%s may be specified once; use repeated --suite selection::... for multiple selection sources", f.name)
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("--%s must not be empty", f.name)
	}
	f.value = value
	f.set = true
	return nil
}

func appendSelectionShorthand(paths suiteFlag, selection, set singleValueFlag) (suiteFlag, error) {
	if selection.set != set.set {
		if selection.set {
			return nil, fmt.Errorf("--selection requires --set")
		}
		return nil, fmt.Errorf("--set requires --selection")
	}
	result := append(suiteFlag(nil), paths...)
	if !selection.set {
		return result, nil
	}
	result = append(result, "selection::"+selection.value+"#"+strings.TrimSpace(set.value))
	return result, nil
}
func (s suiteFlag) first() string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func validateAuthMode(mode string) error {
	switch strings.TrimSpace(mode) {
	case "", "auth_json", "codex_api_key", "codex_access_token", "openai_api_key":
		return nil
	default:
		return fmt.Errorf("--auth-mode must be auth_json, codex_api_key, openai_api_key, or codex_access_token")
	}
}

// Validate before flag.Parse, which otherwise echoes an invalid flag value.
func validatePrivateEnvArguments(args []string) error {
	for i := 0; i < len(args); i++ {
		name, raw, inline := strings.Cut(strings.TrimPrefix(args[i], "-"), "=")
		if name != "agent-env" && name != "-agent-env" {
			continue
		}
		if !inline {
			i++
			if i >= len(args) {
				return fmt.Errorf("--agent-env requires KEY=VALUE")
			}
			raw = args[i]
		}
		var value envFlag
		if err := value.Set(raw); err != nil {
			return fmt.Errorf("invalid --agent-env: %w", err)
		}
	}
	return nil
}
