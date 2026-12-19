package platform

import (
	"errors"
	"fmt"
	"strings"
)

type Platform string

const (
	PlatformLinuxARM64 Platform = "linux/arm64"
	PlatformLinuxAMD64 Platform = "linux/amd64"
)

type Target string

const TargetAuto Target = "auto"

type Mode string

const (
	ModeNative    Mode = "native"
	ModeEmulation Mode = "emulation"
)

type Policy struct {
	Requested    Target   `json:"requested"`
	DaemonNative Platform `json:"daemon_native"`
	Effective    Platform `json:"effective"`
	Mode         Mode     `json:"mode"`
}

var (
	ErrNativeUnavailable = errors.New("native image platform unavailable")
	ErrPlatformMismatch  = errors.New("image platform mismatch")
)

type NativeUnavailableError struct {
	CaseID    string
	Reference string
	Required  Platform
	Actual    Platform
	Operation string
	Cause     error
}

func (e *NativeUnavailableError) Error() string {
	actual := "not available"
	if e.Actual != "" {
		actual = string(e.Actual)
	}
	message := fmt.Sprintf("native platform %s is unavailable for case %q image %q during %s (actual: %s); provide an image or build recipe that supports %s, or explicitly request another platform to opt into emulation", e.Required, e.CaseID, e.Reference, e.Operation, actual, e.Required)
	if e.Cause != nil {
		message += ": " + e.Cause.Error()
	}
	return message
}

func (e *NativeUnavailableError) Unwrap() error {
	return e.Cause
}

func (e *NativeUnavailableError) Is(target error) bool {
	return target == ErrNativeUnavailable
}

type MismatchError struct {
	CaseID    string
	Reference string
	Expected  Platform
	Actual    Platform
	Source    string
}

func (e *MismatchError) Error() string {
	actual := "not available"
	if e.Actual != "" {
		actual = string(e.Actual)
	}
	return fmt.Sprintf("%s image %q for case %q has platform %s, expected %s", e.Source, e.Reference, e.CaseID, actual, e.Expected)
}

func (e *MismatchError) Is(target error) bool {
	return target == ErrPlatformMismatch
}

func ParseTarget(raw string) (Target, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == string(TargetAuto) {
		return TargetAuto, nil
	}
	parsed, err := Parse(trimmed)
	if err != nil {
		return "", err
	}
	return Target(parsed), nil
}

func Parse(raw string) (Platform, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[0] != "linux" {
		return "", fmt.Errorf("platform %q must be linux/arm64 or linux/amd64", raw)
	}
	architecture := normalizeArchitecture(parts[1])
	switch architecture {
	case "arm64":
		return PlatformLinuxARM64, nil
	case "amd64":
		return PlatformLinuxAMD64, nil
	default:
		return "", fmt.Errorf("platform %q uses unsupported architecture %q", raw, parts[1])
	}
}

func Resolve(target Target, daemonRaw string) (Policy, error) {
	requested, err := ParseTarget(string(target))
	if err != nil {
		return Policy{}, fmt.Errorf("parse target platform: %w", err)
	}
	daemon, err := Parse(daemonRaw)
	if err != nil {
		return Policy{}, fmt.Errorf("parse selected Docker daemon platform: %w", err)
	}
	effective := daemon
	if requested != TargetAuto {
		effective = Platform(requested)
	}
	mode := ModeNative
	if effective != daemon {
		mode = ModeEmulation
	}
	return Policy{Requested: requested, DaemonNative: daemon, Effective: effective, Mode: mode}, nil
}

func normalizeArchitecture(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "aarch64", "arm64", "arm64/v8":
		return "arm64"
	case "x86_64", "x86-64", "amd64":
		return "amd64"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}
