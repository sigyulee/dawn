package selections

import "fmt"

// ErrorCode identifies a stable selection-pack validation failure.
type ErrorCode string

const (
	ErrInvalidSource          ErrorCode = "invalid_source"
	ErrMissingManifest        ErrorCode = "missing_manifest"
	ErrMalformedManifest      ErrorCode = "malformed_manifest"
	ErrUnknownSchema          ErrorCode = "unknown_schema"
	ErrUnsafeID               ErrorCode = "unsafe_id"
	ErrUnsafePath             ErrorCode = "unsafe_path"
	ErrDuplicateTask          ErrorCode = "duplicate_task"
	ErrDuplicateSet           ErrorCode = "duplicate_set"
	ErrDuplicateSetAssignment ErrorCode = "duplicate_set_assignment"
	ErrUnknownSet             ErrorCode = "unknown_set"
	ErrSetCountMismatch       ErrorCode = "set_count_mismatch"
	ErrSymlinkEntry           ErrorCode = "symlink_entry"
	ErrArchiveTooLarge        ErrorCode = "archive_too_large"
	ErrManifestTooLarge       ErrorCode = "manifest_too_large"
	ErrArchiveEntryLimit      ErrorCode = "archive_entry_limit"
)

// ValidationError carries machine-readable failure context for callers.
type ValidationError struct {
	Code         ErrorCode
	Field        string
	RawPath      string
	ResolvedPath string
	Detail       string
}

func (e *ValidationError) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("selection %s", e.Code)
	}
	return fmt.Sprintf("selection %s: %s", e.Code, e.Detail)
}

func validationError(code ErrorCode, field, detail string) *ValidationError {
	return &ValidationError{Code: code, Field: field, Detail: detail}
}

func pathValidationError(code ErrorCode, rawPath, resolvedPath, detail string) *ValidationError {
	return &ValidationError{Code: code, RawPath: rawPath, ResolvedPath: resolvedPath, Detail: detail}
}
