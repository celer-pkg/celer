package fileio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/logger"
)

const (
	defaultUserAgent  = "celer"
	fallbackUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type httpStatusError struct {
	code   int
	status string
}

func (h httpStatusError) Error() string {
	return fmt.Sprintf("unexpected status: %s", h.status)
}

type downloader struct {
	url        string
	downloads  string
	archive    string
	tmpDir     string
	maxRetries int
	timeout    time.Duration
	headers    map[string]string
}

func NewDownloader(url, downloads string) *downloader {
	return &downloader{
		url:        url,
		downloads:  downloads,
		maxRetries: 3,
	}
}

func (d *downloader) SetArchive(archive string) *downloader {
	d.archive = sanitizeFileName(archive)
	return d
}

func (d *downloader) SetMaxRetries(maxRetries int) *downloader {
	if maxRetries < 1 {
		maxRetries = 1
	}
	d.maxRetries = maxRetries
	return d
}

func (d *downloader) SetTimeout(timeout time.Duration) *downloader {
	if timeout < 0 {
		timeout = 0
	}
	d.timeout = timeout
	return d
}

func (d *downloader) SetTmpDir(tmpDir string) *downloader {
	d.tmpDir = tmpDir
	return d
}

func (d *downloader) AppendHeader(key, value string) {
	if d.headers == nil {
		d.headers = make(map[string]string)
	}
	d.headers[key] = value
}

// Start downloads the file and retries transient failures until the timeout
// expires or maxRetries attempts have been made.
func (d downloader) Start(httpClient *http.Client) (downloaded string, err error) {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}

	var (
		lastErr   error
		retryable bool
	)
	ctx := context.Background()

	if d.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d.timeout)
		defer cancel()
	}

	attempt := 1
	for ; attempt <= d.maxRetries; attempt++ {
		downloaded, retryable, err = d.startOnce(ctx, httpClient, defaultUserAgent)

		// Some hosts reject unknown clients with 403. A real browser UA usually
		// passes, so give it one try before counting this attempt as failed.
		var statusErr *httpStatusError
		if errors.As(err, &statusErr) && statusErr.code == http.StatusForbidden {
			logger.PrintWarning("Download rejected with 403, retrying with a browser User-Agent.")
			downloaded, retryable, err = d.startOnce(ctx, httpClient, fallbackUserAgent)
		}
		if err != nil {
			lastErr = err
			logger.Printf(logger.Warning, "Download failed (attempt %d/%d): %v\n", attempt, d.maxRetries, err)
			if !retryable || attempt == d.maxRetries {
				break
			}
			if waitErr := waitForRetry(ctx, retryDelay(attempt)); waitErr != nil {
				lastErr = waitErr
				break
			}
			continue
		}

		return downloaded, nil
	}

	return "", fmt.Errorf("download failed after %d attempts -> %w", attempt, lastErr)
}

func (d downloader) startOnce(ctx context.Context, httpClient *http.Client, userAgent string) (downloaded string, retryable bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.url, nil)
	if err != nil {
		return "", false, fmt.Errorf("create request -> %w", err)
	}

	req.Header.Set("User-Agent", userAgent)
	for k, v := range d.headers {
		req.Header.Set(k, v)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", true, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		code := resp.StatusCode
		retryable = code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500
		return "", retryable, &httpStatusError{code: code, status: resp.Status}
	}

	fileName, err := resolveFileName(resp)
	if err != nil {
		return "", false, err
	}
	targetName := fileName
	if d.archive != "" {
		targetName = d.archive
	}
	if !filepath.IsLocal(targetName) {
		return "", false, fmt.Errorf("invalid file name %q", targetName)
	}

	// Download into a task-owned tmp dir so concurrent downloads never clash.
	var downloadTmpDir string
	if d.tmpDir != "" {
		if err := os.MkdirAll(d.tmpDir, os.ModePerm); err != nil {
			return "", false, fmt.Errorf("cannot create download tmp dir -> %w", err)
		}
		downloadTmpDir, err = os.MkdirTemp(d.tmpDir, "")
	} else {
		downloadTmpDir, err = dirs.NewTmpFilesDir()
	}
	if err != nil {
		return "", false, fmt.Errorf("cannot create download tmp dir -> %w", err)
	}
	defer os.RemoveAll(downloadTmpDir)

	tmpFile := filepath.Join(downloadTmpDir, targetName)
	file, err := os.Create(tmpFile)
	if err != nil {
		return "", false, fmt.Errorf("create temp file -> %w", err)
	}

	// Copy to local file with progress.
	progress := logger.NewProgressBar(logger.OpDownload, targetName, resp.ContentLength)
	if _, err := io.Copy(io.MultiWriter(file, progress), resp.Body); err != nil {
		file.Close()
		return "", true, fmt.Errorf("copy body -> %w", err)
	}
	if err := file.Close(); err != nil {
		return "", false, fmt.Errorf("close temp file -> %w", err)
	}

	// Move to workspace/downloads.
	downloaded = filepath.Join(d.downloads, targetName)
	if err := MoveFile(tmpFile, downloaded); err != nil {
		return "", false, fmt.Errorf("move downloaded file -> %w", err)
	}
	return downloaded, false, nil
}

func resolveFileName(resp *http.Response) (string, error) {
	if name := getFileNameFromResponse(resp); name != "" {
		return name, nil
	}

	if resp.Request != nil && resp.Request.URL != nil {
		if name := sanitizeFileName(resp.Request.URL.Path); name != "" {
			return name, nil
		}
	}
	return "", fmt.Errorf("cannot determine file name from URL or Content-Disposition")
}

func retryDelay(attempt int) time.Duration {
	if attempt > 6 {
		attempt = 6
	}
	return time.Duration(1<<(attempt-1)) * time.Second
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
