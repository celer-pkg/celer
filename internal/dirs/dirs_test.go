package dirs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useTempWorkspace points WorkspaceDir/TmpDir at a throwaway dir for the
// duration of the test.
func useTempWorkspace(t *testing.T) string {
	t.Helper()
	origWorkspaceDir := WorkspaceDir
	origTmpDir := TmpDir
	tmpDir := t.TempDir()
	WorkspaceDir = tmpDir
	TmpDir = filepath.Join(tmpDir, "tmp", "celer")

	t.Cleanup(func() {
		WorkspaceDir = origWorkspaceDir
		TmpDir = origTmpDir
	})
	return tmpDir
}

// NewTmpFilesDir must create a unique dir under the Celer-owned tmp dir,
// never return the parent itself, and never collide across calls.
func TestNewTmpFilesDir(t *testing.T) {
	useTempWorkspace(t)

	// TmpDir itself does not need to pre-exist.
	first, err := NewTmpFilesDir()
	if err != nil {
		t.Fatalf("NewTmpFilesDir failed: %v", err)
	}
	if filepath.Dir(first) != TmpDir {
		t.Fatalf("NewTmpFilesDir returned %q, want a dir directly under %q", first, TmpDir)
	}
	if info, err := os.Stat(first); err != nil || !info.IsDir() {
		t.Fatalf("expected created dir %q, stat err: %v", first, err)
	}
	if base := filepath.Base(first); !strings.HasPrefix(base, "files-") {
		t.Fatalf("dir name %q does not start with 'files-'", base)
	}

	second, err := NewTmpFilesDir()
	if err != nil {
		t.Fatalf("NewTmpFilesDir failed: %v", err)
	}
	if second == first {
		t.Fatalf("two calls returned the same dir %q", first)
	}
}

// NewTmpStagingDir must create a unique staging dir under the Celer-owned tmp
// dir, prefixed with the port's name@version.
func TestNewTmpStagingDir(t *testing.T) {
	useTempWorkspace(t)

	const nameVersion = "ffmpeg@5.1.6"
	first, err := NewTmpStagingDir(nameVersion)
	if err != nil {
		t.Fatalf("NewTmpStagingDir failed: %v", err)
	}
	if filepath.Dir(first) != TmpDir {
		t.Fatalf("NewTmpStagingDir returned %q, want a dir directly under %q", first, TmpDir)
	}
	if info, err := os.Stat(first); err != nil || !info.IsDir() {
		t.Fatalf("expected created dir %q, stat err: %v", first, err)
	}
	if base := filepath.Base(first); !strings.HasPrefix(base, "staging-"+nameVersion+"-") {
		t.Fatalf("dir name %q does not start with 'staging-%s-'", base, nameVersion)
	}

	second, err := NewTmpStagingDir(nameVersion)
	if err != nil {
		t.Fatalf("NewTmpStagingDir failed: %v", err)
	}
	if second == first {
		t.Fatalf("two calls returned the same dir %q", first)
	}

	// Different ports must never share a staging dir.
	other, err := NewTmpStagingDir("x264@stable")
	if err != nil {
		t.Fatalf("NewTmpStagingDir failed: %v", err)
	}
	if other == first {
		t.Fatalf("different ports returned the same staging dir %q", first)
	}
}

// CleanTmp must remove only celer runtime entries under ctmp and keep
// everything else, including files in the user's tmp directory.
func TestCleanTmp(t *testing.T) {
	workspace := useTempWorkspace(t)
	legacyTmp := filepath.Join(workspace, "tmp")

	staging := filepath.Join(TmpDir, "staging-foo@1.0-123")
	files := filepath.Join(TmpDir, "files-456")
	keep := filepath.Join(TmpDir, "keep-me")
	for _, dir := range []string{staging, files, keep} {
		if err := os.MkdirAll(dir, os.ModePerm); err != nil {
			t.Fatalf("mkdir %q: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(staging, "nested"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write nested file: %v", err)
	}
	lock := filepath.Join(TmpDir, ".celer.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatalf("write lock file: %v", err)
	}

	// Legacy tmp user files must never be touched.
	userFile := filepath.Join(legacyTmp, "files-notes.txt")
	userDir := filepath.Join(legacyTmp, "staging-docs")
	if err := os.MkdirAll(userDir, os.ModePerm); err != nil {
		t.Fatalf("mkdir user dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "test.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write user dir file: %v", err)
	}
	if err := os.WriteFile(userFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("write user file: %v", err)
	}

	if err := CleanTmp(); err != nil {
		t.Fatalf("CleanTmp failed: %v", err)
	}

	for _, gone := range []string{staging, files} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %q to be removed, stat err: %v", gone, err)
		}
	}
	for _, kept := range []string{keep, lock, userFile, filepath.Join(userDir, "test.txt")} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("expected %q to be kept, stat err: %v", kept, err)
		}
	}
}

// The workspace lock must be exclusive and non-blocking, and usable again
// after release.
func TestAcquireLock(t *testing.T) {
	useTempWorkspace(t)

	unlock1, ok, err := AcquireLock()
	if err != nil || !ok {
		t.Fatalf("first AcquireLock() ok=%v err=%v, want ok=true", ok, err)
	}

	unlock2, ok, err := AcquireLock()
	if err != nil {
		t.Fatalf("second AcquireLock() err=%v, want nil", err)
	}
	if ok {
		unlock2()
		t.Fatalf("second AcquireLock() ok=true, want false while lock is held")
	}

	unlock1()

	unlock3, ok, err := AcquireLock()
	if err != nil || !ok {
		t.Fatalf("AcquireLock() after release ok=%v err=%v, want ok=true", ok, err)
	}
	unlock3()
}
