package setup

import (
	"context"
	"fmt"
	"sync"
	"time"

	"dawn.local/dawn/cli/internal/compiler"
	"dawn.local/dawn/cli/internal/selections"
	"dawn.local/dawn/cli/internal/wizard"
	"dawn.local/dawn/runner/runner-core/runbundle"
	"dawn.local/dawn/runner/runner-local/localexecutor"
)

type Config struct {
	// Home is Dawn's application directory, defaulting to ~/.dawn.
	Home                    string
	DefinitionPath          string
	DockerBinary            string
	PrepareImages           func(context.Context, localexecutor.ImagePrepareConfig, []runbundle.Case, func(localexecutor.ImageProgress)) ([]runbundle.Case, error)
	PrepareImagesWithPolicy func(context.Context, localexecutor.ImagePrepareConfig, []runbundle.Case, func(localexecutor.ImageProgress)) (localexecutor.ImagePreparationResult, error)
	MaterializeSelection    func(context.Context, selections.MaterializeInput) (selections.MaterializedSelection, error)
	Now                     func() time.Time
}

// PreparationTimings records nullable run-level source and image durations.
type PreparationTimings struct {
	SourceMilliseconds *int64 `json:"source_milliseconds,omitempty"`
	ImageMilliseconds  *int64 `json:"image_milliseconds,omitempty"`
}

type PreparedRun struct {
	Bundle             runbundle.Bundle
	Executor           localexecutor.Config
	OutputRoot         string
	CacheRoot          string
	Name               string
	PreparationTimings *PreparationTimings
}

func (r PreparedRun) String() string {
	return fmt.Sprintf("PreparedRun{Name:%q Bundle:%q Credentials:[redacted]}", r.Name, r.Bundle.BundleID)
}
func (r PreparedRun) GoString() string { return r.String() }

type preparation struct {
	key     string
	suites  compiler.PreparedSuites
	auth    selectedAuth
	timings PreparationTimings
}

type Session struct {
	config     Config
	defaults   wizard.Draft
	mu         sync.Mutex
	generation uint64
	prepared   map[string]preparation
}
