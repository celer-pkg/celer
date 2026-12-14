package dirs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useTempWorkspace points WorkspaceDir at a throwaway dir for the duration of
// the test. Only WorkspaceDir matters here: both NewTmpFilesDir and
// NewTmpStagingDir derive their parent from it.
func useTempWorkspace(t *testing.T) string {
	t.Helper()
	origWorkspaceDir := WorkspaceDir
	origTmpDir := TmpDir
	tmpDir := t.TempDir()
	WorkspaceDir = tmpDir
	TmpDir = filepath.Join(tmpDir, "tmp")

	t.Cleanup(func() {
		WorkspaceDir = origWorkspaceDir
		TmpDir = origTmpDir
	})
	return tmpDir
}

// NewTmpFilesDir must create a unique dir directly under <workspace>/tmp,
// never return the parent itself, and never collide across calls.
func TestNewTmpFilesDir(t *testing.T) {
	ws := useTempWorkspace(t)
	tmpRoot := filepath.Join(ws, "tmp")

	// tmp itself does not need to pre-exist.
	first, err := NewTmpFilesDir()
	if err != nil {
		t.Fatalf("NewTmpFilesDir failed: %v", err)
	}
	if filepath.Dir(first) != tmpRoot {
		t.Fatalf("NewTmpFilesDir returned %q, want a dir directly under %q", first, tmpRoot)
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

// NewTmpStagingDir must create a unique staging dir under <workspace>/tmp,
// prefixed with the port's name@version.
func TestNewTmpStagingDir(t *testing.T) {
	ws := useTempWorkspace(t)
	tmpRoot := filepath.Join(ws, "tmp")

	const nameVersion = "ffmpeg@5.1.6"
	first, err := NewTmpStagingDir(nameVersion)
	if err != nil {
		t.Fatalf("NewTmpStagingDir failed: %v", err)
	}
	if filepath.Dir(first) != tmpRoot {
		t.Fatalf("NewTmpStagingDir returned %q, want a dir directly under %q", first, tmpRoot)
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

// CleanTmp must remove only celer-owned entries and keep everything else.
func TestCleanTmp(t *testing.T) {
	workspace := useTempWorkspace(t)
	tmpRoot := filepath.Join(workspace, "tmp")

	staging := filepath.Join(tmpRoot, "staging-foo@1.0-123")
	files := filepath.Join(tmpRoot, "files-456")
	keep := filepath.Join(tmpRoot, "keep-me")
	for _, dir := range []string{staging, files, keep} {
		if err := os.MkdirAll(dir, os.ModePerm); err != nil {
			t.Fatalf("mkdir %q: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(staging, "nested"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write nested file: %v", err)
	}
	lock := filepath.Join(tmpRoot, ".celer.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatalf("write lock file: %v", err)
	}

	if err := CleanTmp(); err != nil {
		t.Fatalf("CleanTmp failed: %v", err)
	}

	for _, gone := range []string{staging, files} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %q to be removed, stat err: %v", gone, err)
		}
	}
	for _, kept := range []string{keep, lock} {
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
