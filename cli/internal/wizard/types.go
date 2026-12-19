package wizard

import (
	"context"
	"errors"
	"fmt"

	"dawn.local/dawn/runner/runner-core/platform"
)

type AuthMode string

const MaxConcurrentAgents = 256

const (
	AuthFile   AuthMode = "auth_file"
	CodexKey   AuthMode = "codex_key"
	CodexToken AuthMode = "codex_token"
	OpenAIKey  AuthMode = "openai_key"
)

type Basics struct {
	Name            string
	AuthMode        AuthMode
	AuthValue       string `json:"-"`
	Suites          []string
	Concurrency     int
	OutputRoot      string
	CacheRoot       string
	ScratchRoot     string
	ImageArchiveDir string
	VolumeRoot      string
	DockerContext   string
	TargetPlatform  platform.Target
}

type Draft struct {
	Basics
	Model                string
	Effort               string
	Samples              int
	TimeoutSeconds       int
	RetryCount           int
	FailFast             bool
	ExecutionMode        string
	ExecutionProfile     string
	CodexVersion         string
	AgentDeadlineSeconds int
	ObservedInputTokens  int64
	ObservedOutputTokens int64
	ObservedTotalTokens  int64
}

// Prepared contains local sources ready for the existing compiler and runner.
type Prepared struct {
	ID         string
	SuitePaths []string
	CaseCount  int
	Summary    string
	Platform   *platform.Policy
}

// StoragePath pairs the user's literal path with the backend-normalized target.
type StoragePath struct {
	Field        string
	RawPath      string
	ResolvedPath string
}

// StorageInspection reports missing storage without creating it.
type StorageInspection struct {
	Paths   []StoragePath
	Missing []StoragePath
}

// SelectionSet is one validated set exposed by a read-only metadata inspection.
type SelectionSet struct {
	Name      string
	TaskCount int
	Purpose   string
}

// SelectionPack is safe metadata for one JSON or ZIP selection source.
type SelectionPack struct {
	Path string
	Name string
	Sets []SelectionSet
}

type RecoveryKind string

const (
	RecoveryChooseFile  RecoveryKind = "choose_file"
	RecoveryChooseSuite RecoveryKind = "choose_suite"
	RecoveryChooseSet   RecoveryKind = "choose_set"
	RecoveryImport      RecoveryKind = "import_selection"
	RecoveryChangePath  RecoveryKind = "change_path"
	RecoveryRetry       RecoveryKind = "retry"
)

// PathError identifies the field and literal/resolved paths needed for recovery.
type PathError struct {
	Field        string
	RawPath      string
	ResolvedPath string
	Recovery     RecoveryKind
	Detail       string
	Err          error
}

func (e *PathError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s path raw=%q resolved=%q: %s: %v", e.Field, e.RawPath, e.ResolvedPath, e.Detail, e.Err)
	}
	return fmt.Sprintf("%s path raw=%q resolved=%q: %s", e.Field, e.RawPath, e.ResolvedPath, e.Detail)
}

func (e *PathError) Unwrap() error { return e.Err }

// Progress reports actual backend work. Emit must not contain credentials.
type Progress struct {
	Stage   string
	Message string
}

// Prepare must honor cancellation and stop emitting before it returns.
// ValidateAuth, when supplied, runs before Prepare in the same cancellable job.
type Config struct {
	Defaults           Draft
	Prepare            func(context.Context, Basics, func(Progress)) (Prepared, error)
	ValidateAuth       func(context.Context, Basics) error
	InspectStorage     func(Basics) (StorageInspection, error)
	InspectSelection   func(string) (SelectionPack, error)
	ListDockerContexts func(context.Context) ([]string, error)
}

type Result struct {
	Draft
	Prepared Prepared
}

var ErrCancelled = errors.New("onboarding cancelled")

func (b Basics) String() string {
	return fmt.Sprintf("Basics{Name:%q AuthMode:%s AuthValue:[redacted] Suites:%d Concurrency:%d}", b.Name, b.AuthMode, len(b.Suites), b.Concurrency)
}

func (b Basics) GoString() string { return b.String() }

func (d Draft) String() string {
	return fmt.Sprintf("Draft{%s Model:%q Effort:%q Samples:%d}", d.Basics, d.Model, d.Effort, d.Samples)
}

func (d Draft) GoString() string { return d.String() }

func (r Result) String() string {
	return fmt.Sprintf("Result{%s Cases:%d}", r.Draft, r.Prepared.CaseCount)
}

func (r Result) GoString() string { return r.String() }
