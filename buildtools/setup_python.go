package buildtools

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildtools/python"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/envs"
	"github.com/celer-pkg/celer/internal/cmd"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/logger"
	"github.com/celer-pkg/celer/pkgcache"

	"github.com/BurntSushi/toml"
)

var PythonTool *python.PythonTool

// GetDefaultPythonVersion returns the default Python version for the current platform.
// - Windows: reads from buildtools/static TOML python tool definition (via GetDefaultPythonVersion from build_tools.go)
// - Linux/macOS: returns detected system python3 version.
func GetDefaultPythonVersion() string {
	// For Windows, delegate to build_tools implementation.
	if runtime.GOOS == "windows" {
		return getWindowsDefaultPythonVersion()
	} else { // For Linux/macOS, detect system python3 version.
		return python.GetSystemPythonVersion()
	}
}

func pipInstall(ctx context.Context, pipConfig context.PythonConfig, specs *[]string) error {
	// Get python version from project config if available, otherwise use default version.
	pythonVersion := GetDefaultPythonVersion()
	pythonConfig := ctx.Project().GetPythonConfig()
	if pythonConfig != nil && pythonConfig.GetVersion() != "" {
		pythonVersion = pythonConfig.GetVersion()
	}
	venvDir := getPythonVenvPath(pythonVersion, ctx.Project().GetName())

	// Setup python using conda.
	if err := setupPython(ctx, pythonVersion); err != nil {
		return fmt.Errorf("failed to setup python -> %w", err)
	}

	// Collect python package installSpecs that are not installed in the venv.
	// python3:mako@1.2.0 -> mako==1.2.0
	var (
		positions    = make(map[string]int, len(*specs))
		installSpecs []string
	)
	for _, spec := range *specs {
		if !strings.HasPrefix(spec, "python3:") && !strings.HasPrefix(spec, "python:") {
			continue
		}

		// Format python library name version.
		formated, err := formatPythonSpec(spec)
		if err != nil {
			return err
		}

		// The venv holds one version per distribution, so keep only the last spec of each.
		name, _ := parseNameVersion(formated)
		key := normalizedDistName(name)
		if position, ok := positions[key]; ok {
			installSpecs[position] = formated
			continue
		}

		if isPackageInstalled(formated, venvDir) {
			continue
		}
		positions[key] = len(installSpecs)
		installSpecs = append(installSpecs, formated)
	}

	// Nothing to do; still make sure the python bin dir is on PATH.
	if len(installSpecs) == 0 {
		return finishPipInstall(specs, venvDir)
	}

	// Persistent wheelhouse per python minor version, shared across all specs as
	// pip's --find-links target.
	minorVersion := normalizeVersion(pythonVersion)
	wheelhouseDir := filepath.Join(dirs.DownloadsDir, "wheelhouse-"+minorVersion)
	if err := os.MkdirAll(wheelhouseDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to mkdir wheelhouse '%s' -> %w", wheelhouseDir, err)
	}

	pkgCache := ctx.PkgCache()
	var wheelCache pkgcache.PythonWheelCache
	if pkgCache != nil {
		wheelCache = pkgCache.GetPythonWheelCache()
	}
	canRestore := pkgCache != nil && !ctx.Offline() && wheelCache != nil
	canStore := canRestore && !pkgCache.IsReadOnly()
	wheelPlatformScope := fmt.Sprintf("py%s-%s-%s", minorVersion, runtime.GOOS, runtime.GOARCH)

	// —— Try to install every spec straight from the persistent wheelhouse ————————————————————————————————————
	if wheelhouseHasDistributions(wheelhouseDir) {
		if err := PythonTool.TryInstallFromWheelhouse(installSpecs, wheelhouseDir); err == nil {
			return finishPipInstall(specs, venvDir)
		}
	}

	// Process each spec independently so its wheels are cached under
	// python-wheels/<platform>/<name>/<version>/ and reused across machines.
	for _, spec := range installSpecs {
		name, version := parseNameVersion(spec)
		cacheKey := filepath.Join(wheelPlatformScope, name, version)

		// —— Restore this spec's cached wheels from pkgcache into the wheelhouse ——————————————————————————————
		restored := false
		if canRestore {
			if ok, err := wheelCache.Restore(cacheKey, wheelhouseDir); err != nil {
				logger.Printf(logger.Warning, "[✘] failed to restore python wheel cache for '%s': %v\n", spec, err)
			} else {
				restored = ok
			}
		}

		// Build the resolved wheel set (including its dependencies) into a fresh
		// tmp dir, then merge it into the wheelhouse and store it into pkgcache.
		buildWheels := func() error {
			tmpDir, err := dirs.NewTmpFilesDir()
			if err != nil {
				return fmt.Errorf("failed to create tmp dir for pip wheel -> %w", err)
			}
			defer os.RemoveAll(tmpDir)

			if err := PythonTool.PipWheel([]string{spec}, tmpDir, pipConfig); err != nil {
				return fmt.Errorf("failed to build python wheels %v -> %w", spec, err)
			}
			if err := fileio.MergeDir(tmpDir, wheelhouseDir); err != nil {
				return fmt.Errorf("failed to merge wheels into wheelhouse -> %w", err)
			}
			if canStore {
				if err := wheelCache.Store(cacheKey, tmpDir); err != nil {
					logger.Printf(logger.Warning, "[✘] failed to cache python wheels for '%s': %v\n", spec, err)
				}
			}
			return nil
		}

		// On cache miss, build wheels before installing.
		if !restored {
			if err := buildWheels(); err != nil {
				return err
			}
		}

		// Install this spec from the wheelhouse finally.
		if err := PythonTool.InstallFromWheelhouse([]string{spec}, wheelhouseDir); err != nil {
			// Older cache entries may contain only source distributions, whose PEP 517
			// build dependencies need not be present in the wheelhouse. Rebuild them
			// into wheels when online.
			if !restored || ctx.Offline() {
				return fmt.Errorf("failed to install python package '%s' -> %w", spec, err)
			}
			logger.Printf(logger.Warning, "[!] cached python wheels for '%s' are not installable offline, rebuilding: %v\n", spec, err)
			if err := buildWheels(); err != nil {
				return err
			}
			if err := PythonTool.InstallFromWheelhouse([]string{spec}, wheelhouseDir); err != nil {
				return fmt.Errorf("failed to install python package '%s' -> %w", spec, err)
			}
		}
	}
	return finishPipInstall(specs, venvDir)
}

// finishPipInstall removes python3:python: entries from the libraries list and ensures the venv bin dir is on PATH.
func finishPipInstall(packages *[]string, venvDir string) error {
	// Remove python3:xxx and python:xxx from list.
	*packages = slices.DeleteFunc(*packages, func(element string) bool {
		return strings.HasPrefix(element, "python3:") || strings.HasPrefix(element, "python:")
	})

	// Always ensure Python bin directory is in PATH.
	envs.AppendPythonBinDir(venvDir)
	return nil
}

func wheelhouseHasDistributions(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() && pkgcache.IsPythonDistribution(entry.Name()) {
			return true
		}
	}
	return false
}

// parseNameVersion splits a pip requirement specifier "name==version" into its name
// and version. A spec without a version pins nothing and returns an empty version.
func parseNameVersion(spec string) (name, version string) {
	if name, version, ok := strings.Cut(spec, "=="); ok {
		return name, version
	}
	return spec, ""
}

// setupPython sets up Python with a specific version.
// Strategy: Try system Python first, fallback to conda if version mismatches.
func setupPython(ctx context.Context, pythonVersion string) error {
	// Quick return only if version hasn't changed AND venv still exists on disk.
	envDir := getPythonVenvPath(pythonVersion, ctx.Project().GetName())
	if PythonTool != nil && PythonTool.Version == pythonVersion && fileio.PathExists(envDir) {
		return nil
	}

	// Try to use system Python first if versions match or empty.
	useSystemPython := false
	systemPythonVer := GetDefaultPythonVersion()
	versionMatches := normalizeVersion(systemPythonVer) == normalizeVersion(pythonVersion)
	if pythonVersion == "" || versionMatches {
		useSystemPython = true
	}

	var currentPython python.Python
	var isCondaPython bool = false
	if useSystemPython { // Use system Python if version matches.
		currentPython = &python.SystemPython{}
	} else { // Fallback to conda if system Python doesn't match or doesn't exist.
		condaTool, err := FindBuildTool(ctx, "conda")
		if err != nil {
			return fmt.Errorf("failed to find conda tool for python setup -> %w", err)
		}
		if err := condaTool.validate(); err != nil {
			return fmt.Errorf("failed to prepare conda tool for python setup -> %w", err)
		}
		currentPython = python.NewCondaPython(ctx, condaTool.Archive, condaTool.Version, pythonVersion)
		isCondaPython = true
	}

	if err := currentPython.Setup(); err != nil {
		return fmt.Errorf("failed to setup Python %s -> %w", pythonVersion, err)
	}

	// Create version specific python environment if not exist.
	pythonExec, err := currentPython.GetExecutable()
	if err != nil {
		return fmt.Errorf("failed to detect python executable for version %s -> %w", pythonVersion, err)
	}

	// For conda Python, compute the lib directory for LD_LIBRARY_PATH on Linux/macOS
	var condaLibDir string
	if isCondaPython && runtime.GOOS != "windows" {
		// conda python executable is typically at {conda_env}/bin/python
		// so its lib is at {conda_env}/lib
		pythonDir := filepath.Dir(pythonExec) // get the bin directory.
		condaLibDir = filepath.Join(filepath.Dir(pythonDir), "lib")
	}

	// Detect Python major version to choose the venv creation method and the
	// correct executable name on disk.
	majorVersion := "3"
	if strings.HasPrefix(pythonVersion, "2") {
		majorVersion = "2"
	}

	// Use virtual environment python with platform-specific paths.
	var venvPythonPath, venvPipPath, venvBinDir string
	if runtime.GOOS == "windows" {
		venvPythonPath = filepath.Join(envDir, "Scripts", "python.exe")
		venvPipPath = filepath.Join(envDir, "Scripts", "pip.exe")
		venvBinDir = filepath.Join(envDir, "Scripts")
	} else {
		pythonExeName := expr.If(majorVersion == "2", "python", "python3")
		venvPythonPath = filepath.Join(envDir, "bin", pythonExeName)
		venvPipPath = filepath.Join(envDir, "bin", "pip")
		venvBinDir = filepath.Join(envDir, "bin")
	}

	// Ensure a complete venv exists.
	const maxAttempts = 2
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if fileio.PathExists(venvPythonPath) && fileio.PathExists(venvPipPath) {
			break
		}

		// Remove incomplete env dir and create new venv.
		if fileio.PathExists(envDir) {
			logger.PrintWarning("Python venv at %s is incomplete, removing and recreating (attempt %d/%d).", envDir, attempt, maxAttempts)
			if err := os.RemoveAll(envDir); err != nil {
				return fmt.Errorf("failed to remove incomplete python venv %s -> %w", envDir, err)
			}
		}
		if err := createPythonVenv(majorVersion, pythonExec, envDir, condaLibDir); err != nil {
			return err
		}
	}
	if !fileio.PathExists(venvPythonPath) || !fileio.PathExists(venvPipPath) {
		return fmt.Errorf("python virtual environment is incomplete at %s after %d attempts (missing python or pip)", envDir, maxAttempts)
	}

	// Save python info as global variable.
	PythonTool = python.NewPythonTool(venvPythonPath, venvBinDir, envDir, pythonVersion, condaLibDir)
	return nil
}

// createPythonVenv creates the virtual environment at envDir for the given
// Python executable.
func createPythonVenv(majorVersion, pythonExec, envDir, condaLibDir string) error {
	var command string
	if majorVersion == "2" {
		// Python2 doesn't have built-in venv module, need to use virtualenv package.
		// First, ensure virtualenv is installed.
		var installBuilder strings.Builder
		if condaLibDir != "" {
			fmt.Fprintf(&installBuilder, "LD_LIBRARY_PATH=%s ", condaLibDir)
		}
		fmt.Fprintf(&installBuilder, "%s -m pip install --quiet virtualenv", pythonExec)
		installCmd := installBuilder.String()

		executor := cmd.NewExecutor("[install virtualenv for python2]", installCmd)
		if err := executor.Execute(); err != nil {
			return fmt.Errorf("failed to install virtualenv for Python2 -> %w", err)
		}

		// Create venv using virtualenv.
		var cmdBuilder strings.Builder
		if condaLibDir != "" {
			fmt.Fprintf(&cmdBuilder, "LD_LIBRARY_PATH=%s ", condaLibDir)
		}
		fmt.Fprintf(&cmdBuilder, "%s -m virtualenv %s", pythonExec, envDir)
		command = cmdBuilder.String()
	} else {
		// Python3 has built-in venv module.
		var installBuilder strings.Builder
		if condaLibDir != "" {
			fmt.Fprintf(&installBuilder, "LD_LIBRARY_PATH=%s ", condaLibDir)
		}
		fmt.Fprintf(&installBuilder, "%s -m venv %s", pythonExec, envDir)
		command = installBuilder.String()
	}

	executor := cmd.NewExecutor("[create python venv]", command)
	if err := executor.Execute(); err != nil {
		return fmt.Errorf("failed to create python venv -> %w", err)
	}
	return nil
}

func getPythonVenvPath(pythonVersion, projectName string) string {
	// Normalize version to minor version format for directory name (e.g., 3.10.5 -> 3.10)
	minorVersion := pythonVersion
	if strings.Count(pythonVersion, ".") > 1 {
		parts := strings.Split(pythonVersion, ".")
		minorVersion = parts[0] + "." + parts[1]
	}
	return filepath.Join(dirs.WorkspaceDir, "installed", fmt.Sprintf("venv-%s@%s", minorVersion, projectName))
}

// isPackageInstalled checks if a Python package is already installed, at exactly
// the pinned version.
// This avoids frequent PyPI requests that could lead to IP blocking.
func isPackageInstalled(packageName string, venvDir string) bool {
	libDir := filepath.Join(venvDir, expr.If(runtime.GOOS == "windows", "Lib", "lib"))
	if !fileio.PathExists(libDir) {
		return false
	}

	// Split into name and optional version:
	// "MarkupSafe==2.1.0" -> ("MarkupSafe", "2.1.0").
	name, version, _ := strings.Cut(packageName, "==")

	// versionGlob is the version segment in dist-info/egg-info dir names:
	// exact "2.1.0" when pinned, or "*" when any version is acceptable.
	versionGlob := "*"
	if version != "" {
		versionGlob = version
	}

	// Pip names a metadata directory after the normalized distribution name:
	// "gyp-next" is written as "gyp_next-<version>.dist-info".
	distName := normalizedDistName(name)

	var packageDirPattern, distInfoPattern, eggInfoPattern string
	switch runtime.GOOS {
	case "windows":
		// Windows: Lib/site-packages/{name} and Lib/site-packages/{name}-{version}.dist-info.
		packageDirPattern = filepath.Join(libDir, "site-packages", name)
		distInfoPattern = filepath.Join(libDir, "site-packages", distName+"-"+versionGlob+".dist-info")
		eggInfoPattern = filepath.Join(libDir, "site-packages", distName+"-"+versionGlob+".egg-info")

	case "linux", "darwin":
		// Linux/Darwin: lib/python*/site-packages/{name} and lib/python*/site-packages/{name}-{version}.dist-info.
		packageDirPattern = filepath.Join(libDir, "python*", "site-packages", name)
		distInfoPattern = filepath.Join(libDir, "python*", "site-packages", distName+"-"+versionGlob+".dist-info")
		eggInfoPattern = filepath.Join(libDir, "python*", "site-packages", distName+"-"+versionGlob+".egg-info")

	default:
		panic("unsupported os: " + runtime.GOOS)
	}

	// The import directory alone says nothing about the version, so it only counts
	// for a spec that pins nothing; a pinned spec must find that exact version.
	patterns := []string{distInfoPattern, eggInfoPattern}
	if version == "" {
		patterns = append(patterns, packageDirPattern)
	}

	for _, pattern := range patterns {
		if matches, err := filepath.Glob(pattern); err == nil && len(matches) > 0 {
			return true
		}
	}

	return false
}

// normalizedDistName returns a distribution name the way pip writes it in metadata
// directory names (PEP 503): lowercase, with runs of '-', '_' and '.' collapsed
// into one '_'. "gyp-next" is stored as "gyp_next-<version>.dist-info".
var repeatedSeparator = regexp.MustCompile(`[-_.]+`)

func normalizedDistName(name string) string {
	normalized := repeatedSeparator.ReplaceAllString(strings.ToLower(name), "_")
	return strings.Trim(normalized, "_")
}

// getWindowsDefaultPythonVersion reads Python version from static TOML.
func getWindowsDefaultPythonVersion() string {
	// Determine current architecture.
	arch := expr.FormatProcessor(runtime.GOARCH)
	staticFile := fmt.Sprintf("static/%s-%s.toml", arch, runtime.GOOS)
	bytes, err := static.ReadFile(staticFile)
	if err != nil {
		panic(fmt.Sprintf("failed to read %s", staticFile))
	}

	var buildTools BuildTools
	if err := toml.Unmarshal(bytes, &buildTools); err != nil {
		panic(fmt.Sprintf("failed to decode %s: %s", staticFile, err))
	}

	pythonTool, err := buildTools.findTool(nil, "python3")
	if err == nil && pythonTool != nil && pythonTool.Version != "" {
		return pythonTool.Version
	}

	panic("failed to read windows default python version")
}

func shouldUseConda(ctx context.Context) bool {
	// If no Python config or version is specified, use system Python.
	pythonConfig := ctx.Project().GetPythonConfig()
	if pythonConfig == nil || pythonConfig.GetVersion() == "" {
		return false
	}

	// Use conda if specified Python version doesn't match system
	// default version to avoid potential version mismatch issues.
	systemDefault := GetDefaultPythonVersion()
	return normalizeVersion(pythonConfig.GetVersion()) != normalizeVersion(systemDefault)
}

func normalizeVersion(fullVersion string) string {
	parts := strings.Split(fullVersion, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return fullVersion
}

// formatPythonSpec converts a build tool spec to a pip requirement spec.
// The version is mandatory: python3:mako@1.2.0 -> mako==1.2.0.
func formatPythonSpec(spec string) (string, error) {
	original := strings.TrimSpace(spec)
	stripped := strings.TrimPrefix(strings.TrimPrefix(original, "python3:"), "python:")
	name, version, ok := strings.Cut(stripped, "@")
	name, version = strings.TrimSpace(name), strings.TrimSpace(version)

	if !ok || name == "" || version == "" {
		return "", fmt.Errorf("invalid python package spec %q, it should be like python3:name@version", original)
	}
	return name + "==" + version, nil
}
