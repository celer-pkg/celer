package cmake

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const testWorkspace = "/workspace"

func assertNoAbsPaths(t *testing.T, packageDir string) {
	t.Helper()
	if err := CheckCMakeAbsPaths(packageDir, testWorkspace); err != nil {
		t.Fatalf("CheckCMakeAbsPaths() = %v, want nil", err)
	}
}

func TestCheckCMakeAbsPaths_NoAbsPaths(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mylibConfig.cmake"), `set(_IMPORT_PREFIX "${CMAKE_CURRENT_LIST_DIR}/..")
INTERFACE_LINK_LIBRARIES "/workspace-other/lib/libfoo.so"
set(MYLIB_DIR "/workspace/other")
`)

	assertNoAbsPaths(t, dir)
}

func TestCheckCMakeAbsPaths_DetectsAbsPaths(t *testing.T) {
	relFile := filepath.Join("lib", "cmake", "mylib", "mylibTargets.cmake")

	tests := []struct {
		name string
		line string
	}{
		{"INTERFACE_LINK_LIBRARIES", `INTERFACE_LINK_LIBRARIES "/workspace/lib/libfoo.so"`},
		{"INTERFACE_INCLUDE_DIRECTORIES", `INTERFACE_INCLUDE_DIRECTORIES "/workspace/include"`},
		{"IMPORTED_LOCATION", `IMPORTED_LOCATION_RELEASE "/workspace/lib/libfoo.so"`},
		{"IMPORTED_LINK_INTERFACE_LIBRARIES", `IMPORTED_LINK_INTERFACE_LIBRARIES_RELEASE "/workspace/lib/libfoo.so"`},
		{"_IMPORT_PREFIX", `set(_IMPORT_PREFIX "/workspace/packages/mylib")`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, relFile), test.line)

			err := CheckCMakeAbsPaths(dir, testWorkspace)
			if err == nil {
				t.Fatal("CheckCMakeAbsPaths() = nil, want abs path error")
			}
			want := fmt.Sprintf("%s: line 1: %s", relFile, test.line)
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("CheckCMakeAbsPaths() error = %q, want it to contain %q", err, want)
			}
		})
	}
}

func TestCheckCMakeAbsPaths_ReportsAllAbsPaths(t *testing.T) {
	dir := t.TempDir()
	relFile := filepath.Join("lib", "cmake", "mylib", "mylibTargets.cmake")
	writeFile(t, filepath.Join(dir, relFile), `INTERFACE_LINK_LIBRARIES "/workspace/lib/libfoo.so"
INTERFACE_INCLUDE_DIRECTORIES "/workspace/include"
`)

	err := CheckCMakeAbsPaths(dir, testWorkspace)
	if err == nil {
		t.Fatal("CheckCMakeAbsPaths() = nil, want abs path error")
	}

	first := fmt.Sprintf(`%s: line 1: INTERFACE_LINK_LIBRARIES "/workspace/lib/libfoo.so"`, relFile)
	second := fmt.Sprintf(`%s: line 2: INTERFACE_INCLUDE_DIRECTORIES "/workspace/include"`, relFile)
	msg := err.Error()
	if !strings.Contains(msg, first+" -> "+second) {
		t.Fatalf("CheckCMakeAbsPaths() error = %q, want abs paths joined by ' -> '", msg)
	}
	if !strings.Contains(msg, "This usually means") {
		t.Fatalf("CheckCMakeAbsPaths() error = %q, want remediation hint", msg)
	}
}

func TestCheckCMakeAbsPaths_SkipsComments(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mylibTargets.cmake"), `  # INTERFACE_LINK_LIBRARIES "/workspace/lib/libfoo.so"
`)

	assertNoAbsPaths(t, dir)
}

func TestCheckCMakeAbsPaths_IgnoresNonCmakeFiles(t *testing.T) {
	dir := t.TempDir()
	line := `INTERFACE_LINK_LIBRARIES "/workspace/lib/libfoo.so"`
	writeFile(t, filepath.Join(dir, "mylibConfig.cmake.in"), line)
	writeFile(t, filepath.Join(dir, "README.txt"), line)

	assertNoAbsPaths(t, dir)
}

func TestCheckCMakeAbsPaths_NonexistentDir(t *testing.T) {
	assertNoAbsPaths(t, filepath.Join(t.TempDir(), "does-not-exist"))
}
