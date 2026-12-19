package selections

// SourceKind identifies the supported on-disk selection-pack representation.
type SourceKind string

const (
	SourceJSON SourceKind = "json"
	SourceZIP  SourceKind = "zip"
)

// Source records the immutable upstream repository identity declared by a pack.
type Source struct {
	Repository string
	Commit     string
}

// EvidenceFile identifies a source file reviewed for a task.
type EvidenceFile struct {
	Path        string
	GitBlobSHA1 string
}

// Task is the typed, read-only metadata for one selected benchmark task.
type Task struct {
	ID                         string
	Suite                      string
	Sets                       []string
	Title                      string
	Capability                 string
	CasePath                   string
	PromptPath                 string
	TestEntrypoint             string
	ReviewedTestOrMetadataPath string
	EvidenceFiles              []EvidenceFile
}

// SetSummary describes one named selection set and its declared cardinality.
type SetSummary struct {
	Name      string
	Purpose   string
	TaskCount int
}

// Manifest is the validated selection metadata document.
type Manifest struct {
	SchemaVersion int
	Name          string
	Source        Source
	Sets          []SetSummary
	Tasks         []Task
}

// Inspection is a validated manifest plus the source path and representation.
type Inspection struct {
	Manifest   Manifest
	SourcePath string
	SourceKind SourceKind
}

// Selection is the exact set requested by selection::<path>#<set>.
type Selection struct {
	Manifest     Manifest
	Set          SetSummary
	Tasks        []Task
	RawSource    string
	ResolvedPath string
	SourceKind   SourceKind
}
