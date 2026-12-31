package fileio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/celer-pkg/celer/internal/dirs"
)

func newTestDownloader(t *testing.T, rawURL string) *downloader {
	t.Helper()
	root := t.TempDir()
	return NewDownloader(rawURL, filepath.Join(root, "downloads")).SetTmpDir(root)
}

func writeBlocker(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), os.ModePerm); err != nil {
		t.Fatal(err)
	}
	return blocker
}

func TestNewDownloaderAndSetters(t *testing.T) {
	downloader := NewDownloader("http://example.com/file.txt", "downloads")
	if downloader.url != "http://example.com/file.txt" || downloader.downloads != "downloads" || downloader.maxRetries != 3 || downloader.timeout != 0 {
		t.Fatalf("NewDownloader() = %+v", downloader)
	}
	if got := downloader.SetArchive("archive.zip"); got != downloader || downloader.archive != "archive.zip" {
		t.Fatal("SetArchive() did not update archive")
	}
	if got := downloader.SetMaxRetries(5); got != downloader || downloader.maxRetries != 5 {
		t.Fatal("SetMaxRetries() did not update maxRetries")
	}
	if got := downloader.SetMaxRetries(0); got != downloader || downloader.maxRetries != 1 {
		t.Fatalf("SetMaxRetries(0) maxRetries = %d, want 1", downloader.maxRetries)
	}
	if got := downloader.SetTimeout(5 * time.Second); got != downloader || downloader.timeout != 5*time.Second {
		t.Fatal("SetTimeout() did not update timeout")
	}
	if got := downloader.SetTimeout(-1); got != downloader || downloader.timeout != 0 {
		t.Fatalf("SetTimeout(-1) timeout = %v, want 0", downloader.timeout)
	}
	if got := downloader.SetTmpDir("tmp"); got != downloader || downloader.tmpDir != "tmp" {
		t.Fatal("SetTmpDir() did not update tmpDir")
	}
}

func TestSetArchiveSanitizes(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"archive.zip", "archive.zip"},
		{"../archive.zip", "archive.zip"},
		{`..\archive.zip`, "archive.zip"},
		{"nested/archive.zip", "archive.zip"},
		{"..", ""},
		{"", ""},
	}

	for _, test := range tests {
		downloader := NewDownloader("http://example.com/file", "downloads")
		downloader.SetArchive(test.input)
		if downloader.archive != test.want {
			t.Errorf("SetArchive(%q).archive = %q, want %q", test.input, downloader.archive, test.want)
		}
	}
}

func TestAppendHeader(t *testing.T) {
	var got http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	downloader := newTestDownloader(t, server.URL+"/file.txt")
	downloader.AppendHeader("X-Test", "old")
	downloader.AppendHeader("X-Test", "new")
	downloader.AppendHeader("Accept", "application/custom")

	if _, err := downloader.Start(http.DefaultClient); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if got.Get("User-Agent") != defaultUserAgent {
		t.Fatalf("User-Agent = %q, want %q", got.Get("User-Agent"), defaultUserAgent)
	}
	if got.Get("X-Test") != "new" {
		t.Fatalf("X-Test = %q, want %q", got.Get("X-Test"), "new")
	}
	if got.Get("Accept") != "application/custom" {
		t.Fatalf("Accept = %q, want %q", got.Get("Accept"), "application/custom")
	}
}

func TestDownload(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		archive string
		client  *http.Client
	}{
		{"archive", "/test.txt", "text.txt", http.DefaultClient},
		{"no archive", "/source.txt", "", nil},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			const content = "test content"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(content))
			}))
			defer server.Close()

			downloader := newTestDownloader(t, server.URL+test.path)
			if test.archive != "" {
				downloader.SetArchive(test.archive)
			}
			downloaded, err := downloader.Start(test.client)
			if err != nil {
				t.Fatalf("Start() error = %v", err)
			}

			name := test.archive
			if name == "" {
				name = filepath.Base(test.path)
			}
			want := filepath.Join(downloader.downloads, name)
			if downloaded != want {
				t.Fatalf("downloaded = %q, want %q", downloaded, want)
			}
			data, err := os.ReadFile(downloaded)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != content {
				t.Fatalf("downloaded content = %q, want %q", data, content)
			}
			if test.archive != "" {
				if _, err := os.Stat(filepath.Join(downloader.downloads, "test.txt")); !os.IsNotExist(err) {
					t.Fatal("original URL filename should not exist when archive name is set")
				}
			}
		})
	}
}

func TestDownloadRetryFailureCount(t *testing.T) {
	attemptCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attemptCount++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	maxRetries := 3
	downloader := newTestDownloader(t, server.URL+"/test.txt")
	downloader.SetMaxRetries(maxRetries)

	_, err := downloader.Start(http.DefaultClient)
	if err == nil {
		t.Fatal("Start() error = nil, want failure after retries")
	}
	if attemptCount != maxRetries {
		t.Fatalf("attempts = %d, want %d", attemptCount, maxRetries)
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("failed after %d attempts", maxRetries)) {
		t.Fatalf("Start() error = %v, want attempt count", err)
	}
}

func TestDownloadRetrySuccessAfterFailures(t *testing.T) {
	attemptCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attemptCount++
		if attemptCount < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	downloader := newTestDownloader(t, server.URL+"/test.txt")
	downloaded, err := downloader.Start(http.DefaultClient)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if attemptCount != 2 {
		t.Fatalf("attempts = %d, want 2", attemptCount)
	}
	if want := filepath.Join(downloader.downloads, "test.txt"); downloaded != want {
		t.Fatalf("downloaded = %q, want %q", downloaded, want)
	}
}

func TestDownload404NotRetried(t *testing.T) {
	attemptCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attemptCount++
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	downloader := newTestDownloader(t, server.URL+"/missing.txt")
	downloader.SetMaxRetries(3)

	_, err := downloader.Start(http.DefaultClient)
	if err == nil {
		t.Fatal("Start() error = nil, want error for 404")
	}
	if attemptCount != 1 {
		t.Fatalf("attempts = %d, want 1", attemptCount)
	}
	if !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "after 1 attempts") {
		t.Fatalf("Start() error = %v, want 404 and one attempt", err)
	}
}

func TestDownloadTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer server.Close()

	downloader := newTestDownloader(t, server.URL+"/file.txt")
	downloader.SetMaxRetries(1)
	downloader.SetTimeout(100 * time.Millisecond)

	_, err := downloader.Start(http.DefaultClient)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Start() error = %v, want context.DeadlineExceeded", err)
	}
}

func TestDownloadTimeoutDuringRetry(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	downloader := newTestDownloader(t, server.URL+"/file.txt")
	downloader.SetMaxRetries(3)
	downloader.SetTimeout(200 * time.Millisecond)

	_, err := downloader.Start(http.DefaultClient)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Start() error = %v, want context.DeadlineExceeded", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1 before retry wait was canceled", attempts)
	}
}

func TestDownloadForbiddenFallsBackToUserAgent(t *testing.T) {
	var agents []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua := r.Header.Get("User-Agent")
		agents = append(agents, ua)
		if ua == defaultUserAgent {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	downloader := newTestDownloader(t, server.URL+"/file.txt")
	downloader.SetMaxRetries(1)

	downloaded, err := downloader.Start(http.DefaultClient)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if len(agents) != 2 || agents[0] != defaultUserAgent || agents[1] != fallbackUserAgent {
		t.Fatalf("User-Agent sequence = %q, want [%q %q]", agents, defaultUserAgent, fallbackUserAgent)
	}
	if _, err := os.Stat(downloaded); err != nil {
		t.Fatalf("downloaded file missing: %v", err)
	}
}

func TestDownloadForbiddenFallbackFails(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	downloader := newTestDownloader(t, server.URL+"/file.txt")

	_, err := downloader.Start(http.DefaultClient)
	if err == nil {
		t.Fatal("Start() error = nil, want 403 error")
	}
	if attempts != 2 {
		t.Fatalf("requests = %d, want 2 (default UA + fallback UA)", attempts)
	}
	if !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "after 1 attempts") {
		t.Fatalf("Start() error = %v, want 403 and one attempt", err)
	}
}

func TestDownloadInvalidURL(t *testing.T) {
	downloader := NewDownloader("://bad-url", t.TempDir())

	_, err := downloader.Start(http.DefaultClient)
	if err == nil || !strings.Contains(err.Error(), "create request") || !strings.Contains(err.Error(), "after 1 attempts") {
		t.Fatalf("Start() error = %v, want non-retried create request error", err)
	}
}

type errorTransport struct {
	err error
}

func (e errorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, e.err
}

func TestDownloadHTTPClientError(t *testing.T) {
	downloader := newTestDownloader(t, "http://example.invalid/file.txt")
	downloader.SetMaxRetries(1)
	client := &http.Client{Transport: errorTransport{err: errors.New("network down")}}

	_, err := downloader.Start(client)
	if err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("Start() error = %v, want network down error", err)
	}
}

func TestDownloadUsesDefaultTmpDir(t *testing.T) {
	oldTmpDir := dirs.TmpDir
	dirs.TmpDir = filepath.Join(t.TempDir(), "tmp")
	t.Cleanup(func() { dirs.TmpDir = oldTmpDir })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	downloads := filepath.Join(t.TempDir(), "downloads")
	d := NewDownloader(server.URL+"/file.txt", downloads)
	downloaded, err := d.Start(http.DefaultClient)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if want := filepath.Join(downloads, "file.txt"); downloaded != want {
		t.Fatalf("downloaded = %q, want %q", downloaded, want)
	}
}

func TestDownloadErrors(t *testing.T) {
	fileServer := func(t *testing.T, content string) *httptest.Server {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(content))
		}))
		t.Cleanup(server.Close)
		return server
	}

	t.Run("get file name", func(t *testing.T) {
		server := fileServer(t, "data")
		downloader := newTestDownloader(t, server.URL+"/")
		downloader.SetMaxRetries(1)

		_, err := downloader.Start(http.DefaultClient)
		if err == nil || !strings.Contains(err.Error(), "cannot determine file name") {
			t.Fatalf("Start() error = %v, want get file name error", err)
		}
	})

	t.Run("invalid file name", func(t *testing.T) {
		server := fileServer(t, "ok")
		downloader := newTestDownloader(t, server.URL+"/file.txt")
		downloader.archive = ".."
		downloader.SetMaxRetries(1)

		_, err := downloader.Start(http.DefaultClient)
		if err == nil || !strings.Contains(err.Error(), "invalid file name") {
			t.Fatalf("Start() error = %v, want invalid file name error", err)
		}
	})

	t.Run("tmp dir", func(t *testing.T) {
		server := fileServer(t, "ok")

		downloader := newTestDownloader(t, server.URL+"/file.txt")
		downloader.SetTmpDir(writeBlocker(t))
		downloader.SetMaxRetries(1)

		_, err := downloader.Start(http.DefaultClient)
		if err == nil || !strings.Contains(err.Error(), "cannot create download tmp dir") {
			t.Fatalf("Start() error = %v, want tmp dir error", err)
		}
	})

	t.Run("default tmp dir", func(t *testing.T) {
		server := fileServer(t, "ok")
		oldTmpDir := dirs.TmpDir
		dirs.TmpDir = writeBlocker(t)
		t.Cleanup(func() { dirs.TmpDir = oldTmpDir })

		downloader := NewDownloader(server.URL+"/file.txt", filepath.Join(t.TempDir(), "downloads"))
		downloader.SetMaxRetries(1)

		_, err := downloader.Start(http.DefaultClient)
		if err == nil || !strings.Contains(err.Error(), "cannot create download tmp dir") {
			t.Fatalf("Start() error = %v, want default tmp dir error", err)
		}
	})

	t.Run("create file", func(t *testing.T) {
		longName := strings.Repeat("a", 300) + ".txt"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, longName))
			_, _ = w.Write([]byte("data"))
		}))
		defer server.Close()

		downloader := newTestDownloader(t, server.URL+"/file.txt")
		downloader.SetMaxRetries(1)

		_, err := downloader.Start(http.DefaultClient)
		if err == nil || !strings.Contains(err.Error(), "create temp file") {
			t.Fatalf("Start() error = %v, want create file error", err)
		}
	})

	t.Run("copy body", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("short"))
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}))
		defer server.Close()

		downloader := newTestDownloader(t, server.URL+"/file.txt")
		downloader.SetMaxRetries(1)

		_, err := downloader.Start(http.DefaultClient)
		if err == nil || !strings.Contains(err.Error(), "copy body") {
			t.Fatalf("Start() error = %v, want body copy error", err)
		}
	})

	t.Run("move file", func(t *testing.T) {
		server := fileServer(t, "ok")
		downloader := newTestDownloader(t, server.URL+"/file.txt")
		downloader.downloads = writeBlocker(t)
		downloader.SetMaxRetries(1)

		_, err := downloader.Start(http.DefaultClient)
		if err == nil || !strings.Contains(err.Error(), "move downloaded file") {
			t.Fatalf("Start() error = %v, want move error", err)
		}
	})
}

func TestResolveFileName(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		disposition string
		want        string
		wantErr     bool
	}{
		{"content disposition quoted", "/download", `attachment; filename="archive.zip"`, "archive.zip", false},
		{"content disposition unquoted", "/download", `attachment; filename=foo.zip; size=1`, "foo.zip", false},
		{"content disposition utf8", "/download", `attachment; filename*=UTF-8''foo%20bar.zip`, "foo bar.zip", false},
		{"content disposition path traversal", "/download", `attachment; filename="../../evil.zip"`, "evil.zip", false},
		{"invalid header falls back to path", "/fallback.bin", `attachment; filename="bad:name.zip"`, "fallback.bin", false},
		{"url path fallback", "/releases/pkg-1.0.tar.gz", "", "pkg-1.0.tar.gz", false},
		{"missing file name", "/", "", "", true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resp := &http.Response{
				Header:  make(http.Header),
				Request: &http.Request{URL: &url.URL{Path: test.path}},
			}
			if test.disposition != "" {
				resp.Header.Set("Content-Disposition", test.disposition)
			}

			got, err := resolveFileName(resp)
			if test.wantErr {
				if err == nil {
					t.Fatalf("resolveFileName() = %q, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("resolveFileName() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRetryDelay(t *testing.T) {
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{1, time.Second},
		{2, 2 * time.Second},
		{3, 4 * time.Second},
		{6, 32 * time.Second},
		{7, 32 * time.Second},
	}

	for _, tt := range tests {
		if got := retryDelay(tt.attempt); got != tt.want {
			t.Errorf("retryDelay(%d) = %v, want %v", tt.attempt, got, tt.want)
		}
	}
}
