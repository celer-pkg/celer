package dirs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func backupDirs(t *testing.T) {
	t.Helper()
	bakHasWorkspace := HasWorkspace
	bakWorkspaceDir := WorkspaceDir
	bakConfDir := ConfDir
	bakConfPlatformsDir := ConfPlatformsDir
	bakConfProjectsDir := ConfProjectsDir
	bakPortsDir := PortsDir
	bakPackagesDir := PackagesDir
	bakInstalledDir := InstalledDir
	bakBuildtreesDir := BuildtreesDir
	bakDownloadsDir := DownloadsDir
	bakPythonUserBase := PythonUserBase
	bakTmpDir := TmpDir
	bakTestPkgCacheDir := TestPkgCacheDir

	t.Cleanup(func() {
		HasWorkspace = bakHasWorkspace
		WorkspaceDir = bakWorkspaceDir
		ConfDir = bakConfDir
		ConfPlatformsDir = bakConfPlatformsDir
		ConfProjectsDir = bakConfProjectsDir
		PortsDir = bakPortsDir
		PackagesDir = bakPackagesDir
		InstalledDir = bakInstalledDir
		BuildtreesDir = bakBuildtreesDir
		DownloadsDir = bakDownloadsDir
		PythonUserBase = bakPythonUserBase
		TmpDir = bakTmpDir
		TestPkgCacheDir = bakTestPkgCacheDir
	})
}

func tmpWorkspace(t *testing.T) string {
	t.Helper()

	backupDirs(t)
	root := t.TempDir()
	Init(root)

	return root
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, os.ModePerm); err != nil {
		t.Fatalf("mkdir %q: %v", path, err)
	}
}

func mustWriteFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func TestNewTmpFilesDir(t *testing.T) {
	tmpWorkspace(t)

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
		t.Fatalf("two calls should not returned the same dir %q", first)
	}
}

func TestNewTmpFilesDir_MkdirError(t *testing.T) {
	tmpWorkspace(t)

	// "blocker" should be a folder, but we create a file here,
	// so "blocker/tmp" can not be created as a dir then.
	blocker := filepath.Join(t.TempDir(), "blocker")
	mustWriteFile(t, blocker)
	TmpDir = filepath.Join(blocker, "tmp")

	dir, err := NewTmpFilesDir()
	if err == nil {
		t.Fatalf("NewTmpFilesDir() err=nil when TmpDir cannot be created")
	}
	if dir != "" {
		t.Fatalf("NewTmpFilesDir() dir=%q, want empty on error", dir)
	}
	if !strings.Contains(err.Error(), "cannot mkdir tmp dir") {
		t.Fatalf("NewTmpFilesDir() err=%v, want 'cannot mkdir tmp dir' context", err)
	}
}

func TestNewTmpStagingDir(t *testing.T) {
	tmpWorkspace(t)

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
		t.Fatalf("two calls should not returned the same dir %q", first)
	}

	// Different ports must never share a staging dir.
	other, err := NewTmpStagingDir("x264@stable")
	if err != nil {
		t.Fatalf("NewTmpStagingDir failed: %v", err)
	}
	if other == first {
		t.Fatalf("different ports should not returned the same staging dir %q", first)
	}
}

func TestNewTmpStagingDir_MkdirError(t *testing.T) {
	tmpWorkspace(t)

	// "blocker" should be a folder, but we create a file here,
	// so "blocker/tmp" can not be created as a dir then.
	blocker := filepath.Join(t.TempDir(), "blocker")
	mustWriteFile(t, blocker)
	TmpDir = filepath.Join(blocker, "tmp")

	dir, err := NewTmpStagingDir("ffmpeg@5.1.6")
	if err == nil {
		t.Fatalf("NewTmpStagingDir() err=nil when TmpDir cannot be created")
	}
	if dir != "" {
		t.Fatalf("NewTmpStagingDir() dir=%q, want empty on error", dir)
	}
	if !strings.Contains(err.Error(), "cannot mkdir tmp dir") {
		t.Fatalf("NewTmpStagingDir() err=%v, want 'cannot mkdir tmp dir' context", err)
	}
}

func TestCleanTmp(t *testing.T) {
	workspace := tmpWorkspace(t)
	legacyTmp := filepath.Join(workspace, "tmp")

	staging := filepath.Join(TmpDir, "staging-foo@1.0-123")
	files := filepath.Join(TmpDir, "files-456")
	keep := filepath.Join(TmpDir, "keep-me")
	for _, dir := range []string{staging, files, keep} {
		mustMkdirAll(t, dir)
	}
	if err := os.WriteFile(filepath.Join(staging, "nested"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write nested file: %v", err)
	}
	stagingFile := filepath.Join(TmpDir, "staging-single")
	filesFile := filepath.Join(TmpDir, "files-single")
	mustWriteFile(t, stagingFile)
	mustWriteFile(t, filesFile)
	lock := filepath.Join(TmpDir, ".celer.lock")
	mustWriteFile(t, lock)

	// Legacy tmp user files must never be touched.
	userFile := filepath.Join(legacyTmp, "files-notes.txt")
	userDir := filepath.Join(legacyTmp, "staging-docs")
	mustMkdirAll(t, userDir)
	if err := os.WriteFile(filepath.Join(userDir, "test.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write user dir file: %v", err)
	}
	mustWriteFile(t, userFile)

	if err := CleanTmp(); err != nil {
		t.Fatalf("CleanTmp failed: %v", err)
	}

	for _, gone := range []string{staging, files, stagingFile, filesFile} {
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

func TestCleanTmp_MissingDir(t *testing.T) {
	tmpWorkspace(t)

	if err := CleanTmp(); err != nil {
		t.Fatalf("CleanTmp() err=%v, want nil when TmpDir does not exist", err)
	}
}

// CleanTmp must propagate removal errors for matching entries.
func TestCleanTmp_RemoveError(t *testing.T) {
	tmpWorkspace(t)
	origRemoveAll := removeAll
	origRetryDelay := retryDelay
	t.Cleanup(func() {
		removeAll = origRemoveAll
		retryDelay = origRetryDelay
	})

	removeErr := errors.New("remove failed")
	removeAll = func(string) error { return removeErr }
	retryDelay = 0

	mustMkdirAll(t, filepath.Join(TmpDir, "files-123"))

	if err := CleanTmp(); !errors.Is(err, removeErr) {
		t.Fatalf("CleanTmp() err=%v, want %v", err, removeErr)
	}
}

// removeAllWithRetry must retry failed removals up to three attempts and
// return the last error when every attempt fails.
func TestRemoveAllWithRetry(t *testing.T) {
	origRemoveAll := removeAll
	origRetryDelay := retryDelay
	t.Cleanup(func() {
		removeAll = origRemoveAll
		retryDelay = origRetryDelay
	})
	retryDelay = 0

	target := filepath.Join(t.TempDir(), "target")
	errRemove := errors.New("remove failed")

	cases := []struct {
		name      string
		failures  int
		wantErr   bool
		wantCalls int
	}{
		{"succeeds first try", 0, false, 1},
		{"retries then succeeds", 2, false, 3},
		{"returns error after all attempts", 3, true, 3},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			removeAll = func(path string) error {
				calls++
				if path != target {
					t.Errorf("removeAll path = %q, want %q", path, target)
				}
				if calls <= test.failures {
					return errRemove
				}
				return nil
			}

			err := removeAllWithRetry(target)
			if test.wantErr {
				if !errors.Is(err, errRemove) {
					t.Fatalf("removeAllWithRetry() err=%v, want %v", err, errRemove)
				}
			} else if err != nil {
				t.Fatalf("removeAllWithRetry() err=%v, want nil", err)
			}
			if calls != test.wantCalls {
				t.Fatalf("removeAll called %d times, want %d", calls, test.wantCalls)
			}
		})
	}
}

// RemoveAllForTest must delete the test workspace artifacts while keeping
// configuration and ports directories untouched.
func TestRemoveAllForTest(t *testing.T) {
	tmpWorkspace(t)

	// Mkdir test dirs that would be removed later.
	celerToml := filepath.Join(WorkspaceDir, "celer.toml")
	mustWriteFile(t, celerToml)
	for _, dir := range []string{TmpDir, TestPkgCacheDir, PackagesDir, InstalledDir, BuildtreesDir} {
		nested := filepath.Join(dir, "nested")
		mustMkdirAll(t, nested)
		mustWriteFile(t, filepath.Join(nested, "file"))
	}

	// Mkdirs test dirs that would be keep later.
	keepConf := filepath.Join(ConfDir, "projects", "keep.toml")
	mustMkdirAll(t, filepath.Dir(keepConf))
	mustWriteFile(t, keepConf)
	keepPorts := filepath.Join(PortsDir, "p", "port")
	mustMkdirAll(t, keepPorts)

	RemoveAllForTest()

	for _, gone := range []string{celerToml, TmpDir, TestPkgCacheDir, PackagesDir, InstalledDir, BuildtreesDir} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %q to be removed, stat err: %v", gone, err)
		}
	}
	for _, kept := range []string{keepConf, keepPorts} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("expected %q to be kept, stat err: %v", kept, err)
		}
	}
}
