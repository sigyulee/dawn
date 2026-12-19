package selections

import (
	"fmt"

	"dawn.local/dawn/runner/runner-core/runbundle"
)

// MaterializationErrorCode identifies a stable source-materialization failure.
type MaterializationErrorCode string

const (
	ErrRepositoryMismatch   MaterializationErrorCode = "repository_mismatch"
	ErrMissingSuite         MaterializationErrorCode = "missing_suite"
	ErrMissingCase          MaterializationErrorCode = "missing_case"
	ErrEvidenceHashMismatch MaterializationErrorCode = "evidence_hash_mismatch"
	ErrStaleCache           MaterializationErrorCode = "stale_cache"
	ErrUnsafeSourceTree     MaterializationErrorCode = "unsafe_source_tree"
	ErrContentHashMismatch  MaterializationErrorCode = "content_hash_mismatch"
)

// MaterializationError carries actionable suite, case, and source-path context.
type MaterializationError struct {
	Code         MaterializationErrorCode
	Suite        string
	CaseID       string
	Path         string
	RawPath      string
	ResolvedPath string
	Detail       string
	Err          error
}

func (e *MaterializationError) Error() string {
	location := e.Path
	if location == "" {
		location = e.Suite
	}
	if location == "" {
		return fmt.Sprintf("selection materialization %s: %s", e.Code, e.Detail)
	}
	return fmt.Sprintf("selection materialization %s at %q: %s", e.Code, location, e.Detail)
}

func (e *MaterializationError) Unwrap() error { return e.Err }

// MaterializeInput selects a pack set and an explicit suite cache root.
type MaterializeInput struct {
	Source         string
	CacheRoot      string
	RepositoryRoot string
}

// MaterializedSuite is one selected-only suite ready for the compiler.
type MaterializedSuite struct {
	Name string
	Path string
	Git  *runbundle.SuiteGitRef
}

// MaterializedSelection returns immutable suites plus their canonical lock.
type MaterializedSelection struct {
	Root     string
	LockPath string
	Suites   []MaterializedSuite
	Lock     runbundle.SelectionLock
	CacheHit bool
}
