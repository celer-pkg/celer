package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInitAsLocalRepoLongPaths verifies InitAsLocalRepo can index deeply
// nested files (e.g. qtwebengine's chromium sources, whose paths exceed
// Windows MAX_PATH) and configures the repo so line endings are never
// rewritten.
func TestInitAsLocalRepoLongPaths(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	repoDir := t.TempDir()

	// Create a deeply nested file to simulate qtwebengine's long paths.
	deep := []string{
		"qtwebengine", "src", "3rdparty", "chromium", "components",
		"ip_protection", "android", "android_auth_client_lib", "testing",
		"mock_service", "java", "src", "org", "chromium",
		"components", "ip_protection_auth", "mock_service",
	}
	longDir := filepath.Join(append([]string{repoDir}, deep...)...)
	if err := os.MkdirAll(longDir, 0o755); err != nil {
		t.Fatal(err)
	}
	longFile := filepath.Join(longDir, "ConstantResponseService.java")
	if err := os.WriteFile(longFile, []byte("class ConstantResponseService {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if len(longFile) < 100 {
		// Not fatal on Linux, but the path should be representative.
		t.Logf("note: test path is only %d chars", len(longFile))
	}

	if err := InitAsLocalRepo(repoDir, "qtwebengine@test"); err != nil {
		t.Fatalf("InitAsLocalRepo failed: %v", err)
	}

	// core.autocrlf must be off so source files stay byte-identical.
	output, err := exec.Command("git", "-C", repoDir, "config", "core.autocrlf").CombinedOutput()
	if err != nil {
		t.Fatalf("read core.autocrlf: %v (%s)", err, output)
	}
	if got := strings.TrimSpace(string(output)); got != "false" {
		t.Errorf("core.autocrlf = %q, want false", got)
	}

	// The long file must be tracked by the init commit.
	relPath := filepath.ToSlash(filepath.Join(deep...)) + "/ConstantResponseService.java"
	output, err = exec.Command("git", "-C", repoDir, "ls-files", relPath).CombinedOutput()
	if err != nil {
		t.Fatalf("git ls-files: %v (%s)", err, output)
	}
	if strings.TrimSpace(string(output)) == "" {
		t.Errorf("file %s was not indexed", relPath)
	}
}
