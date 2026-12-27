package dirs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	WorkspaceDir     string // "."
	HasWorkspace     bool   // Whether a workspace root was found from the cwd.
	ConfDir          string // "conf"
	ConfPlatformsDir string // "conf/platforms"
	ConfProjectsDir  string // "conf/projects"
	PortsDir         string // "ports"
	PackagesDir      string // "packages"
	InstalledDir     string // "installed"
	BuildtreesDir    string // "buildtrees"
	DownloadsDir     string // "downloads"
	PythonUserBase   string // "PYTHONUSERBASE"
	TmpDir           string // "tmp/celer"
	TestPkgCacheDir  string // "pkg-cache"
)

// Init initialize with specified workspace dir.
func Init(workspaceDir string) {
	WorkspaceDir = workspaceDir
	ConfDir = filepath.Join(WorkspaceDir, "conf")
	ConfPlatformsDir = filepath.Join(WorkspaceDir, "conf", "platforms")
	ConfProjectsDir = filepath.Join(WorkspaceDir, "conf", "projects")
	PortsDir = filepath.Join(WorkspaceDir, "ports")
	PackagesDir = filepath.Join(WorkspaceDir, "packages")
	InstalledDir = filepath.Join(WorkspaceDir, "installed")
	BuildtreesDir = filepath.Join(WorkspaceDir, "buildtrees")
	DownloadsDir = filepath.Join(WorkspaceDir, "downloads")
	PythonUserBase = filepath.Join(WorkspaceDir, ".venv")
	TmpDir = filepath.Join(WorkspaceDir, "tmp", "celer")
	TestPkgCacheDir = filepath.Join(WorkspaceDir, "pkg-cache")
}

// GetPortDir returns the port directory path with first-letter classification.
// For example: GetPortDir("glog", "0.6.0") returns "ports/g/glog/0.6.0"
func GetPortDir(name, version string) string {
	if name == "" {
		return ""
	}

	// Get first character and convert to lowercase
	firstChar := strings.ToLower(string([]rune(name)[0]))
	return filepath.Join(PortsDir, firstChar, name, version)
}

// GetPortPath returns the port.toml file path with first-letter classification.
// For example: GetPortPath("glog", "0.6.0") returns "ports/g/glog/0.6.0/port.toml"
func GetPortPath(name, version string) string {
	return filepath.Join(GetPortDir(name, version), "port.toml")
}

// GetProjectDir returns the directory of a project，
// like "conf/projects/myproject".
func GetProjectDir(name string) string {
	return filepath.Join(ConfProjectsDir, name)
}

// GetProjectPath returns the configuration file of a project,
// like "conf/projects/myproject/project.toml".
func GetProjectPath(name string) string {
	return filepath.Join(GetProjectDir(name), "project.toml")
}

// ParentDir return the parent directory of path.
func ParentDir(path string, levels int) string {
	for range levels {
		parent := filepath.Dir(path)
		if parent == path {
			return parent
		}
		path = parent
	}
	return path
}

// NewTmpFilesDir creates a unique timestamped directory under the Celer-owned
// runtime tmp directory and returns its path.
func NewTmpFilesDir() (string, error) {
	if err := os.MkdirAll(TmpDir, os.ModePerm); err != nil {
		return "", fmt.Errorf("cannot mkdir tmp dir '%s' -> %w", TmpDir, err)
	}

	dir, err := os.MkdirTemp(TmpDir, fmt.Sprintf("files-%d-*", time.Now().UnixNano()))
	if err != nil {
		return "", fmt.Errorf("cannot create tmp files dir -> %w", err)
	}
	return dir, nil
}

// NewTmpStagingDir creates a unique timestamped staging directory under the
// Celer-owned runtime tmp directory and returns its path.
func NewTmpStagingDir(nameVersion string) (string, error) {
	if err := os.MkdirAll(TmpDir, os.ModePerm); err != nil {
		return "", fmt.Errorf("cannot mkdir tmp dir '%s' -> %w", TmpDir, err)
	}

	dir, err := os.MkdirTemp(TmpDir, fmt.Sprintf("staging-%s-%d-*", nameVersion, time.Now().UnixNano()))
	if err != nil {
		return "", fmt.Errorf("cannot create tmp staging dir -> %w", err)
	}
	return dir, nil
}

// CleanTmp removes runtime entries under the Celer-owned tmp directory. Only
// entries created by celer (prefixes "staging-" and "files-") are removed.
func CleanTmp() error {
	entries, err := os.ReadDir(TmpDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	var errs []error
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "staging-") && !strings.HasPrefix(name, "files-") {
			continue
		}
		if err := removeAllWithRetry(filepath.Join(TmpDir, name)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// removeAll and retryDelay are variables so tests can simulate removal
// failures without waiting on real retries.
var (
	removeAll  = os.RemoveAll
	retryDelay = 200 * time.Millisecond
)

// removeAllWithRetry retries removeAll a few times because build tools on
// Windows may release file handles slightly after they exit.
func removeAllWithRetry(path string) error {
	var err error
	for range 3 {
		if err = removeAll(path); err == nil {
			return nil
		}
		time.Sleep(retryDelay)
	}
	return err
}

func RemoveAllForTest() {
	os.RemoveAll(filepath.Join(WorkspaceDir, "celer.toml"))
	os.RemoveAll(TmpDir)
	os.RemoveAll(TestPkgCacheDir)
	os.RemoveAll(PackagesDir)
	os.RemoveAll(InstalledDir)
	os.RemoveAll(BuildtreesDir)
}

func init() {
	currentDir, err := os.Getwd()
	if err != nil {
		panic(fmt.Errorf("cannot get current dir -> %w", err))
	}

	// Find workspace dir from current dir.
	workspaceDir, found := findWorkspaceRoot(currentDir)
	HasWorkspace = found
	Init(workspaceDir)
}

// findWorkspaceRoot walks up from startDir until it finds a directory
// containing celer.toml. If not found, returns startDir unchanged.
func findWorkspaceRoot(currentDir string) (string, bool) {
	dir := currentDir

	for {
		for _, item := range []string{"celer.toml", "conf", "ports"} {
			if _, err := os.Stat(filepath.Join(dir, item)); err == nil {
				return dir, true
			}
		}

		// If reached root, fall back to original dir.
		parent := filepath.Dir(dir)
		if parent == dir {
			return currentDir, false
		}
		dir = parent
	}
}
