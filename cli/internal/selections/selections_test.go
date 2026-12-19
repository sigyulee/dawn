package selections

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectJSONPreservesMetadataAndSetCounts(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"name":"fixture","source":{"repository":"example/repo","commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"sets":{"smoke":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-1","suite":"suite-a","sets":["smoke"],"evidence_files":[{"path":"suite-a/test.sh","git_blob_sha1":"dddddddddddddddddddddddddddddddddddddddd"}],"description":"kept metadata"}]}`)

	// When
	selection, err := Select("selection::" + path + "#smoke")

	// Then
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if selection.Manifest.Name != "fixture" || selection.Manifest.Source.Commit != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("metadata not preserved: %+v", selection.Manifest)
	}
	if selection.Set.Name != "smoke" || selection.Set.TaskCount != 1 || len(selection.Tasks) != 1 {
		t.Fatalf("selection counts = %+v, tasks=%d", selection.Set, len(selection.Tasks))
	}
	if selection.Tasks[0].EvidenceFiles[0].GitBlobSHA1 != "dddddddddddddddddddddddddddddddddddddddd" {
		t.Fatalf("evidence hash not preserved: %+v", selection.Tasks[0].EvidenceFiles)
	}
}

func TestSelectZipReadsOnlyExactManifestEntry(t *testing.T) {
	// Given
	path := writeZip(t, map[string]zipEntry{
		"benchmark_selection/":               {mode: os.ModeDir},
		"benchmark_selection/selection.json": {body: `{"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-a","suite":"suite-a","sets":["set-a"],"evidence_files":[]}]}`},
		"benchmark_selection/ignored.sh":     {body: "must never execute"},
	})

	// When
	selection, err := Select("selection::" + path + "#set-a")

	// Then
	if err != nil || selection.Set.TaskCount != 1 || selection.Tasks[0].ID != "task-a" {
		t.Fatalf("zip selection = %+v, err=%v", selection, err)
	}
}

func TestSelectRejectsDuplicateTaskAssignment(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-a","suite":"suite-a","sets":["set-a"],"evidence_files":[]},{"id":"task-a","suite":"suite-a","sets":["set-a"],"evidence_files":[]}]}`)

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrDuplicateTask {
		t.Fatalf("error = %v, want duplicate task", err)
	}
}

func TestLoadAllowsSameTaskIDInDifferentSuites(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"a"},"set-b":{"n_tasks":1,"purpose":"b"}},"tasks":[{"id":"shared","suite":"suite-a","sets":["set-a"],"evidence_files":[]},{"id":"shared","suite":"suite-b","sets":["set-b"],"evidence_files":[]}]}`)

	// When
	manifest, err := Load(path)

	// Then
	if err != nil || len(manifest.Tasks) != 2 || manifest.Tasks[0].ID != manifest.Tasks[1].ID || manifest.Tasks[0].Suite == manifest.Tasks[1].Suite {
		t.Fatalf("manifest = %+v, err=%v", manifest, err)
	}
}

func TestLoadRejectsDuplicateJSONKeys(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-a","suite":"suite-a","sets":["set-a"],"evidence_files":[]}]}`)

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrMalformedManifest {
		t.Fatalf("error = %v, want duplicate key rejection", err)
	}
}

func TestLoadRejectsUnsafeOptionalTaskPath(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-a","suite":"suite-a","sets":["set-a"],"case_path":"../escape","evidence_files":[]}]}`)

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrUnsafePath {
		t.Fatalf("error = %v, want unsafe optional path", err)
	}
}

func TestSelectRejectsUnsafeEvidencePath(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-a","suite":"suite-a","sets":["set-a"],"evidence_files":[{"path":"../escape.sh","git_blob_sha1":"0000000000000000000000000000000000000000"}]}]}`)

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrUnsafePath {
		t.Fatalf("error = %v, want unsafe path", err)
	}
}

func TestLoadRejectsDuplicateSetAssignment(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-a","suite":"suite-a","sets":["set-a","set-a"],"evidence_files":[]}]}`)

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrDuplicateSetAssignment {
		t.Fatalf("error = %v, want duplicate set assignment", err)
	}
}

func TestLoadRejectsUnknownSchema(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":2,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{},"tasks":[]}`)

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrUnknownSchema {
		t.Fatalf("error = %v, want unknown schema", err)
	}
}

func TestLoadRejectsMalformedKnownType(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":"1","source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{},"tasks":[]}`)

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrMalformedManifest {
		t.Fatalf("error = %v, want malformed manifest", err)
	}
}

func TestSelectRejectsUnknownSet(t *testing.T) {
	// Given
	path := writeManifest(t, `{"schema_version":1,"source":{"repository":"org/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"set-a":{"n_tasks":1,"purpose":"smoke"}},"tasks":[{"id":"task-a","suite":"suite-a","sets":["set-a"],"evidence_files":[]}]}`)

	// When
	_, err := Select("selection::" + path + "#missing")

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrUnknownSet {
		t.Fatalf("error = %v, want unknown set", err)
	}
}

func TestLoadRejectsUnsafeZipEntryAndMissingManifest(t *testing.T) {
	// Given
	traversal := writeZip(t, map[string]zipEntry{"../selection.json": {body: "{}"}})
	missing := writeZip(t, map[string]zipEntry{"benchmark_selection/readme.md": {body: "no manifest"}})

	// When
	_, traversalErr := Load(traversal)
	_, missingErr := Load(missing)

	// Then
	var traversalValidation, missingValidation *ValidationError
	if !errors.As(traversalErr, &traversalValidation) || traversalValidation.Code != ErrUnsafePath {
		t.Fatalf("traversal error = %v, want unsafe path", traversalErr)
	}
	if !errors.As(missingErr, &missingValidation) || missingValidation.Code != ErrMissingManifest {
		t.Fatalf("missing error = %v, want missing manifest", missingErr)
	}
}

func TestLoadRejectsSymlinkZipEntry(t *testing.T) {
	// Given
	path := writeZip(t, map[string]zipEntry{"benchmark_selection/link": {body: "target", mode: os.ModeSymlink}})

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrSymlinkEntry {
		t.Fatalf("error = %v, want symlink entry", err)
	}
}

func TestLoadRejectsOversizedManifest(t *testing.T) {
	// Given
	path := writeManifest(t, strings.Repeat("x", int(maxManifestBytes)+1))

	// When
	_, err := Load(path)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.Code != ErrManifestTooLarge {
		t.Fatalf("error = %v, want oversized manifest", err)
	}
}

func TestInspectErrorRetainsRawAndResolvedSourcePaths(t *testing.T) {
	// Given
	rawPath := "missing-selection.json"
	resolvedPath, err := filepath.Abs(rawPath)
	if err != nil {
		t.Fatal(err)
	}

	// When
	_, err = Inspect(rawPath)

	// Then
	var validationErr *ValidationError
	if !errors.As(err, &validationErr) || validationErr.RawPath != rawPath || validationErr.ResolvedPath != resolvedPath {
		t.Fatalf("error = %+v, want raw/resolved paths", validationErr)
	}
}

type zipEntry struct {
	body string
	mode os.FileMode
}

func writeManifest(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "selection.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeZip(t *testing.T, entries map[string]zipEntry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "selection.zip")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	archive := zip.NewWriter(file)
	for name, entry := range entries {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if entry.mode != 0 {
			header.SetMode(entry.mode)
		}
		writer, err := archive.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bytes.NewBufferString(entry.body).WriteTo(writer); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSetCountsMatchForJSONAndZip(t *testing.T) {
	const manifest = `{"schema_version":1,"source":{"repository":"example/repo","commit":"0000000000000000000000000000000000000000"},"sets":{"a":{"n_tasks":1,"purpose":"a"},"b":{"n_tasks":2,"purpose":"b"}},"tasks":[{"id":"first","suite":"demo","sets":["a","b"],"evidence_files":[]},{"id":"second","suite":"demo","sets":["b"],"evidence_files":[]}]}`
	plain := writeManifest(t, manifest)
	packed := writeZip(t, map[string]zipEntry{"benchmark_selection/selection.json": {body: manifest}})
	for _, path := range []string{plain, packed} {
		for name, count := range map[string]int{"a": 1, "b": 2} {
			result, err := Select("selection::" + path + "#" + name)
			if err != nil {
				t.Fatal(err)
			}
			if result.Set.TaskCount != count || len(result.Tasks) != count {
				t.Fatalf("%s set %s: expected %d entries", path, name, count)
			}
		}
	}
}
