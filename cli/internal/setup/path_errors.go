package setup

import "fmt"

// ResourceKind identifies the configuration resource behind a path failure.
type ResourceKind string

const (
	ResourceAuthFile  ResourceKind = "auth_file"
	ResourceSuite     ResourceKind = "suite"
	ResourceSelection ResourceKind = "selection"
	ResourceOutput    ResourceKind = "output"
	ResourceCache     ResourceKind = "cache"
	ResourceScratch   ResourceKind = "scratch"
	ResourceArchive   ResourceKind = "archive"
	ResourceVolume    ResourceKind = "volume"
)

// RecoveryKind is the UI-safe next action suggested by a path failure.
type RecoveryKind string

const (
	RecoveryChooseFile  RecoveryKind = "choose_file"
	RecoveryChooseSuite RecoveryKind = "choose_suite"
	RecoveryChooseSet   RecoveryKind = "choose_set"
	RecoveryImport      RecoveryKind = "import_selection"
	RecoveryChangePath  RecoveryKind = "change_path"
	RecoveryRetry       RecoveryKind = "retry"
)

// PathError preserves both user input and its normalized filesystem target.
type PathError struct {
	Resource          ResourceKind
	RawPath           string
	ResolvedPath      string
	SuggestedRecovery RecoveryKind
	Detail            string
	Err               error
}

func (e *PathError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s path raw=%q resolved=%q: %s: %v", e.Resource, e.RawPath, e.ResolvedPath, e.Detail, e.Err)
	}
	return fmt.Sprintf("%s path raw=%q resolved=%q: %s", e.Resource, e.RawPath, e.ResolvedPath, e.Detail)
}

func (e *PathError) Unwrap() error { return e.Err }

// StorageRole identifies one configurable Dawn storage location.
type StorageRole string

const (
	StorageOutput  StorageRole = "output"
	StorageCache   StorageRole = "cache"
	StorageScratch StorageRole = "scratch"
	StorageArchive StorageRole = "archive"
	StorageVolume  StorageRole = "volume"
)

// StoragePath pairs the entered storage path with its normalized target.
type StoragePath struct {
	Role         StorageRole
	RawPath      string
	ResolvedPath string
}

// StorageInspection reports absent directories without creating them.
type StorageInspection struct {
	Paths   []StoragePath
	Missing []StoragePath
}
