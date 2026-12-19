package localexecutor

import (
	"context"
	"testing"
	"time"

	"dawn.local/dawn/runner/runner-core/store"
)

func TestCaseTestsUseSelectedDockerContext(t *testing.T) {
	binary := writeFakeDockerBinary(t, "#!/bin/sh\n[ \"$1\" = '--context' ] && [ \"$2\" = 'chosen-daemon' ] || exit 42\nprintf 'selected daemon\\n'\n")
	e := &Executor{dockerBinary: binary, dockerContext: "chosen-daemon"}
	result, err := e.executeContainerCommand(context.Background(), t.TempDir(), "case", "", "container", containerCommandSpec{Cwd: "/work", Command: []string{"true"}, Timeout: time.Second, StdoutRole: store.ArtifactRoleTestStdout, StderrRole: store.ArtifactRoleTestStderr})
	if err != nil || result.ExitCode != 0 {
		t.Fatalf("tests reached wrong engine: exit=%d err=%v", result.ExitCode, err)
	}
}
