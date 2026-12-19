package wizard

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

var exactCodexVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)

func parseRuntime(values map[string]string, draft Draft) (Draft, map[string]string) {
	errors := make(map[string]string)
	draft.Model = strings.TrimSpace(values["model"])
	draft.Effort = strings.TrimSpace(values["effort"])
	requestedVersion, versionProvided := values["codex-version"]
	if versionProvided {
		draft.CodexVersion = strings.TrimSpace(requestedVersion)
	} else if draft.CodexVersion == "" {
		draft.CodexVersion = "latest"
	}
	if draft.Model == "" {
		errors["model"] = "모델 핸들을 입력하세요."
	}
	if draft.Effort == "" {
		errors["effort"] = "추론 강도를 입력하세요."
	}
	if versionProvided && draft.CodexVersion == "" {
		errors["codex-version"] = "Codex 버전 요청값을 입력하세요."
	}
	if draft.ExecutionProfile == "clean" {
		if draft.AuthMode != AuthFile {
			errors["profile"] = "clean 실행 프로필은 auth.json 인증이 필요합니다."
		}
		if !exactCodexVersionPattern.MatchString(draft.CodexVersion) {
			errors["codex-version"] = "clean 실행 프로필은 정확한 숫자 버전(예: 0.154.0)이 필요합니다."
		}
	}
	for _, field := range []struct {
		key     string
		target  *int
		minimum int
	}{
		{"samples", &draft.Samples, 1}, {"timeout", &draft.TimeoutSeconds, 1}, {"retry", &draft.RetryCount, 0},
	} {
		value, err := strconv.Atoi(strings.TrimSpace(values[field.key]))
		if err != nil || value < field.minimum {
			errors[field.key] = strconv.Itoa(field.minimum) + " 이상의 정수를 입력하세요."
			continue
		}
		*field.target = value
	}
	for _, field := range []struct {
		key    string
		target *int64
	}{
		{"input-stop", &draft.ObservedInputTokens}, {"output-stop", &draft.ObservedOutputTokens}, {"total-stop", &draft.ObservedTotalTokens},
	} {
		raw := strings.TrimSpace(values[field.key])
		if raw == "" {
			*field.target = 0
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 {
			errors[field.key] = "비워 두거나 0 이상의 정수를 입력하세요."
			continue
		}
		*field.target = value
	}
	deadline := strings.TrimSpace(values["agent-deadline"])
	if deadline == "" {
		draft.AgentDeadlineSeconds = 0
	} else if value, err := strconv.Atoi(deadline); err != nil || value < 0 {
		errors["agent-deadline"] = "비워 두거나 0 이상의 정수 초를 입력하세요."
	} else {
		draft.AgentDeadlineSeconds = value
	}
	return draft, errors
}

func safeText(value, secret string) string {
	if secret != "" {
		value = strings.ReplaceAll(value, secret, "[redacted]")
	}
	value = ansi.Strip(value)
	if secret != "" {
		value = strings.ReplaceAll(value, secret, "[redacted]")
	}
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, value)
	return value
}

func safeFilesystemDisplay(value, secret string) string {
	if secret != "" {
		value = strings.ReplaceAll(value, secret, "[redacted]")
	}
	var display strings.Builder
	for _, character := range value {
		switch {
		case character <= 0x1f:
			display.WriteRune('\u2400' + character)
		case character == 0x7f:
			display.WriteRune('\u2421')
		case unicode.IsControl(character) || character == '\u2028' || character == '\u2029':
			_, _ = fmt.Fprintf(&display, `‹U+%04X›`, character)
		default:
			display.WriteRune(character)
		}
	}
	return display.String()
}
