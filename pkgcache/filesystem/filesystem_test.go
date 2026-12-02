package filesystem

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/celer-pkg/celer/pkgcache"
)

func newTestFS(t *testing.T) FileSystem {
	t.Helper()

	root := t.TempDir()
	return FileSystem{
		cacheDirRoot: root,
		cacheDirNode: filepath.Join(root, "node"),
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// tmpDirOf mirrors the location doUploadFile uses for its staging dir.
func tmpDirOf(f FileSystem) string {
	return filepath.Join(filepath.Dir(f.cacheDirNode), "tmp")
}

func assertDirEmpty(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected %q to be empty, got %d entries", dir, len(entries))
	}
}

func TestDoUploadFile_UploadsNewFile(t *testing.T) {
	fs := newTestFS(t)
	srcDir := t.TempDir()
	localPath := filepath.Join(srcDir, "pkg-1.0.tar.gz")
	data := []byte("new archive contents")
	writeTestFile(t, localPath, data)

	remotePath := filepath.Join(fs.cacheDirNode, "pkg", "pkg-1.0.tar.gz")
	if err := fs.doUploadFile(localPath, remotePath, sha256Hex(data), nil); err != nil {
		t.Fatalf("doUploadFile() error = %v", err)
	}

	if got := readTestFile(t, remotePath); !bytes.Equal(got, data) {
		t.Fatalf("remote content = %q, want %q", got, data)
	}
	assertDirEmpty(t, tmpDirOf(fs))
}

func TestDoUploadFile_SkipsSameFile(t *testing.T) {
	f := newTestFS(t)
	srcDir := t.TempDir()
	localPath := filepath.Join(srcDir, "pkg.tar.gz")
	data := []byte("already cached")
	writeTestFile(t, localPath, data)

	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	writeTestFile(t, remotePath, data)

	// Pin the mtime so a re-upload (rename) would be observable.
	pinned := filepath.Join(srcDir, "pinned")
	writeTestFile(t, pinned, []byte("x"))
	pinnedInfo, err := os.Stat(pinned)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(remotePath, pinnedInfo.ModTime(), pinnedInfo.ModTime()); err != nil {
		t.Fatal(err)
	}

	if err := f.doUploadFile(localPath, remotePath, sha256Hex(data), nil); err != nil {
		t.Fatalf("doUploadFile() error = %v", err)
	}

	info, err := os.Stat(remotePath)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(pinnedInfo.ModTime()) {
		t.Fatalf("existing cache file was replaced, mtime = %v, want %v", info.ModTime(), pinnedInfo.ModTime())
	}
	if got := readTestFile(t, remotePath); !bytes.Equal(got, data) {
		t.Fatalf("remote content = %q, want %q", got, data)
	}
}

func TestDoUploadFile_OverwritesCorruptFile(t *testing.T) {
	f := newTestFS(t)
	srcDir := t.TempDir()
	localPath := filepath.Join(srcDir, "pkg.tar.gz")
	newData := []byte("fresh contents")
	writeTestFile(t, localPath, newData)

	// The cached file exists but does not match the expected hash.
	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	writeTestFile(t, remotePath, []byte("stale contents"))

	if err := f.doUploadFile(localPath, remotePath, sha256Hex(newData), nil); err != nil {
		t.Fatalf("doUploadFile() error = %v", err)
	}

	if got := readTestFile(t, remotePath); !bytes.Equal(got, newData) {
		t.Fatalf("remote content = %q, want %q", got, newData)
	}
}

func TestDoUploadFile_MissingSource(t *testing.T) {
	f := newTestFS(t)
	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	localPath := filepath.Join(t.TempDir(), "missing.tar.gz")
	err := f.doUploadFile(localPath, remotePath, sha256Hex(nil), nil)
	if err == nil {
		t.Fatal("expected an error for a missing source file")
	}
	if !strings.Contains(err.Error(), "failed to open src file") {
		t.Fatalf("error = %v, want it to mention opening the source file", err)
	}
	if _, statErr := os.Stat(remotePath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("remote file must not be created, stat error = %v", statErr)
	}
	assertDirEmpty(t, tmpDirOf(f))
}

func TestDoUploadFile_ReportsProgress(t *testing.T) {
	f := newTestFS(t)
	srcDir := t.TempDir()
	localPath := filepath.Join(srcDir, "pkg.tar.gz")
	data := []byte("progress payload")
	writeTestFile(t, localPath, data)

	var progress bytes.Buffer
	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	if err := f.doUploadFile(localPath, remotePath, sha256Hex(data), &progress); err != nil {
		t.Fatalf("doUploadFile() error = %v", err)
	}

	if got := progress.String(); got != string(data) {
		t.Fatalf("progress writer got %q, want %q", got, data)
	}
	if got := readTestFile(t, remotePath); !bytes.Equal(got, data) {
		t.Fatalf("remote content = %q, want %q", got, data)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestDoUploadFile_ProgressWriteError(t *testing.T) {
	f := newTestFS(t)
	srcDir := t.TempDir()
	localPath := filepath.Join(srcDir, "pkg.tar.gz")
	data := []byte("payload")
	writeTestFile(t, localPath, data)

	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	sentinel := errors.New("progress failed")
	err := f.doUploadFile(localPath, remotePath, sha256Hex(data), failingWriter{err: sentinel})
	if err == nil {
		t.Fatal("expected an error when the progress writer fails")
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want it to wrap %v", err, sentinel)
	}
	if _, statErr := os.Stat(remotePath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("remote file must not be created, stat error = %v", statErr)
	}
	assertDirEmpty(t, tmpDirOf(f))
}

func TestUploadFile(t *testing.T) {
	f := newTestFS(t)
	srcDir := t.TempDir()
	localPath := filepath.Join(srcDir, "pkg.tar.gz")
	// An empty file keeps the progress bar silent while still exercising the
	// wrapper path through doUploadFile.
	writeTestFile(t, localPath, nil)

	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	if err := f.uploadFile(localPath, remotePath, sha256Hex(nil), "pkg-1.0"); err != nil {
		t.Fatalf("uploadFile() error = %v", err)
	}

	info, err := os.Stat(remotePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		t.Fatalf("remote size = %d, want 0", info.Size())
	}
}

func TestUploadFile_MissingSource(t *testing.T) {
	f := newTestFS(t)
	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")

	err := f.uploadFile(filepath.Join(t.TempDir(), "missing.tar.gz"), remotePath, sha256Hex(nil), "pkg-1.0")
	if err == nil {
		t.Fatal("expected an error for a missing source file")
	}
	if !strings.Contains(err.Error(), "failed to get file info") {
		t.Fatalf("error = %v, want it to mention file info", err)
	}
}

func TestUploadSilent(t *testing.T) {
	f := newTestFS(t)
	srcDir := t.TempDir()
	localPath := filepath.Join(srcDir, "pkg.tar.gz")
	data := []byte("silent payload")
	writeTestFile(t, localPath, data)

	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	if err := f.uploadSilent(localPath, remotePath, sha256Hex(data)); err != nil {
		t.Fatalf("uploadSilent() error = %v", err)
	}

	if got := readTestFile(t, remotePath); !bytes.Equal(got, data) {
		t.Fatalf("remote content = %q, want %q", got, data)
	}
}

func TestDownloadFile(t *testing.T) {
	f := newTestFS(t)
	remotePath := filepath.Join(f.cacheDirNode, "pkg", "pkg-1.0.tar.gz")
	data := []byte("downloaded archive")
	writeTestFile(t, remotePath, data)

	dstDir := t.TempDir()
	downloaded, err := f.downloadFile(dstDir, remotePath, "pkg-1.0")
	if err != nil {
		t.Fatalf("downloadFile() error = %v", err)
	}

	if filepath.Dir(downloaded) != dstDir {
		t.Fatalf("downloaded file %q is not inside %q", downloaded, dstDir)
	}
	if !strings.HasPrefix(filepath.Base(downloaded), "celer-pkgcache-") {
		t.Fatalf("downloaded file %q does not use the cache tmp prefix", downloaded)
	}
	if !strings.HasSuffix(downloaded, ".tar.gz") {
		t.Fatalf("downloaded file %q lost the multi-part extension", downloaded)
	}
	if got := readTestFile(t, downloaded); !bytes.Equal(got, data) {
		t.Fatalf("downloaded content = %q, want %q", got, data)
	}
}

func TestDownloadFile_MissingRemote(t *testing.T) {
	f := newTestFS(t)
	dstDir := t.TempDir()

	downloaded, err := f.downloadFile(dstDir, filepath.Join(f.cacheDirNode, "missing.tar.gz"), "missing")
	if err == nil {
		t.Fatal("expected an error for a missing remote file")
	}
	if downloaded != "" {
		t.Fatalf("downloaded = %q, want empty on error", downloaded)
	}
	if !strings.Contains(err.Error(), "remote file not exist") {
		t.Fatalf("error = %v, want it to mention the missing remote file", err)
	}
}

func TestDownloadFile_MissingDstDir(t *testing.T) {
	f := newTestFS(t)
	remotePath := filepath.Join(f.cacheDirNode, "pkg.tar.gz")
	writeTestFile(t, remotePath, []byte("payload"))

	downloaded, err := f.downloadFile(filepath.Join(t.TempDir(), "does-not-exist"), remotePath, "pkg")
	if err == nil {
		t.Fatal("expected an error for a missing destination dir")
	}
	if downloaded != "" {
		t.Fatalf("downloaded = %q, want empty on error", downloaded)
	}
	if !strings.Contains(err.Error(), "failed to create tmp file") {
		t.Fatalf("error = %v, want it to mention the tmp file", err)
	}
}

func TestInitPkgCache(t *testing.T) {
	t.Run("nil pkg cache", func(t *testing.T) {
		ctx := testContext{version: "v1.2.3"}
		if configs := InitPkgCache(ctx); configs != nil {
			t.Fatalf("InitPkgCache() = %#v, want nil", configs)
		}
	})

	t.Run("nil fs", func(t *testing.T) {
		ctx := testContext{
			pkgCache: testPkgCache{fs: nil},
			version:  "v1.2.3",
		}
		if configs := InitPkgCache(ctx); configs != nil {
			t.Fatalf("InitPkgCache() = %#v, want nil", configs)
		}
	})

	t.Run("empty root", func(t *testing.T) {
		ctx := testContext{
			pkgCache: testPkgCache{fs: &pkgcache.FS{Dir: ""}},
			version:  "v1.2.3",
		}
		if configs := InitPkgCache(ctx); configs != nil {
			t.Fatalf("InitPkgCache() = %#v, want nil", configs)
		}
	})

	t.Run("valid root", func(t *testing.T) {
		root := t.TempDir()
		ctx := testContext{
			pkgCache: testPkgCache{fs: &pkgcache.FS{Dir: root}},
			version:  "v1.2.3",
		}

		configs := InitPkgCache(ctx)
		if configs == nil {
			t.Fatal("InitPkgCache() = nil")
		}

		clientCache, ok := configs.ClientCache.(*ClientCache)
		if !ok || clientCache == nil {
			t.Fatalf("ClientCache = %#v, want *ClientCache", configs.ClientCache)
		}
		downloadCache, ok := configs.DownloadCache.(*DownloadConfig)
		if !ok || downloadCache == nil {
			t.Fatalf("DownloadCache = %#v, want *DownloadConfig", configs.DownloadCache)
		}
		repoCache, ok := configs.RepoCache.(*RepoConfig)
		if !ok || repoCache == nil {
			t.Fatalf("RepoCache = %#v, want *RepoConfig", configs.RepoCache)
		}
		artifactCache, ok := configs.AritifactCache.(*ArtifactConfig)
		if !ok || artifactCache == nil {
			t.Fatalf("AritifactCache = %#v, want *ArtifactConfig", configs.AritifactCache)
		}
		pythonWheelCache, ok := configs.PythonWheelCache.(*PythonWheelConfig)
		if !ok || pythonWheelCache == nil {
			t.Fatalf("PythonWheelCache = %#v, want *PythonWheelConfig", configs.PythonWheelCache)
		}

		wantNodes := map[string]string{
			"clients":          clientCache.cacheDirNode,
			"downloads":        downloadCache.cacheDirNode,
			"repos":            repoCache.cacheDirNode,
			"artifacts-v1.2.x": artifactCache.cacheDirNode,
			"python-wheels":    pythonWheelCache.cacheDirNode,
		}
		for sub, got := range wantNodes {
			if want := filepath.Join(root, sub); got != want {
				t.Errorf("cacheDirNode = %q, want %q", got, want)
			}
		}
	})
}
