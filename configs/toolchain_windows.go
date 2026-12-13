//go:build windows

package configs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildsystems"
	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/cmd"
	"github.com/celer-pkg/celer/internal/env"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"

	"golang.org/x/sys/windows/registry"
)

func (t *Toolchain) Validate() error {
	name := strings.ToLower(strings.TrimSpace(t.Name))

	// An MSVC-family toolchain can be pinned by toolset version instead of by
	// install path. Resolve the actual Visual Studio root and toolset here:
	// through vswhere when url is empty, or from the given local VS root.
	if err := t.resolveMSVCInstall(name); err != nil {
		return err
	}

	// Validate toolchain download url.
	if t.Url == "" {
		return fmt.Errorf("toolchain.url would be http url or local file url, but it's empty")
	}

	// Guess toolchain name.
	if strings.Contains(t.Url, "Microsoft Visual Studio") {
		t.displayName = "Microsoft Visual Studio"
	} else {
		t.displayName = fileio.Base(t.Url)
	}

	// Validate toolchain.sha256.
	if !strings.HasPrefix(t.Url, "file:///") && t.SHA256 == "" {
		return fmt.Errorf("toolchain.sha256 is empty, it's required for verification and caching")
	}

	// Validate toolchain.name.
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("toolchain.name is empty")
	}
	t.Name = strings.ToLower(t.Name)
	if t.Name != "msvc" && t.Name != "clang" && t.Name != "clang-cl" {
		return fmt.Errorf("toolchain.name should be 'msvc', 'clang' or 'clang-cl'")
	}

	// Validate toolchain.system_name.
	if strings.TrimSpace(t.SystemName) == "" {
		return fmt.Errorf("toolchain.system_name is empty")
	}

	// Validate toolchain.system_version.
	if strings.EqualFold(t.SystemName, "android") && t.SystemVersion == "" {
		return fmt.Errorf("toolchain.system_version is not specified for android")
	}

	// Validate toolchain.system_processor.
	if strings.TrimSpace(t.SystemProcessor) == "" {
		return fmt.Errorf("toolchain.system_processor is empty")
	}

	// Validate toolchain prefix path and convert to absolute path.
	if t.Name != "msvc" && t.Name != "clang" && t.Name != "clang-cl" && t.CrosstoolPrefix == "" {
		return fmt.Errorf("toolchain.crosstool_prefix should be like 'x86_64-linux-gnu-', but it's empty")
	}

	// Validate toolchain.host.
	if strings.TrimSpace(t.Host) == "" {
		t.Host = "x86_64-w64-mingw32"
	}

	// Validate toolchain.cc.
	if strings.TrimSpace(t.CC) == "" {
		switch t.Name {
		case "msvc":
			t.CC = "cl.exe"
		case "clang":
			t.CC = "clang.exe"
		case "clang-cl":
			t.CC = "clang-cl.exe"
		default:
			return fmt.Errorf("toolchain.cc is empty")
		}
	}

	// Validate toolchain.cxx.
	if strings.TrimSpace(t.CXX) == "" {
		switch t.Name {
		case "msvc":
			t.CXX = "cl.exe"
		case "clang":
			t.CXX = "clang++.exe"
		case "clang-cl":
			t.CXX = "clang-cl.exe"
		default:
			return fmt.Errorf("toolchain.cxx is empty")
		}
	}

	if strings.TrimSpace(t.LD) == "" {
		switch t.Name {
		case "msvc":
			t.LD = "link.exe"
		case "clang":
			t.LD = "clang.exe"
		case "clang-cl":
			t.LD = "clang-cl.exe"
		default:
			return fmt.Errorf("toolchain.ld is empty")
		}
	}

	if strings.TrimSpace(t.AR) == "" {
		switch t.Name {
		case "msvc":
			t.AR = "lib.exe"
		case "clang", "clang-cl":
			t.AR = "llvm-ar.exe"
		default:
			return fmt.Errorf("toolchain.ar is empty")
		}
	}

	// Validate toolchain.c_standard.
	if strings.TrimSpace(t.CStandard) != "" && !slices.Contains(buildsystems.CStandards, t.CStandard) {
		return fmt.Errorf("toolchain.c_standard should be one of %s", strings.Join(buildsystems.CStandards, ", "))
	}

	// Validate toolchain.cxx_standard.
	if strings.TrimSpace(t.CXXStandard) != "" && !slices.Contains(buildsystems.CXXStandards, t.CXXStandard) {
		return fmt.Errorf("toolchain.cxx_standard should be one of %s", strings.Join(buildsystems.CXXStandards, ", "))
	}

	toolsDir := filepath.Join(t.ctx.Downloads(), "tools")

	switch {
	// Web resource file would be extracted to specified path, so path can not be empty.
	case strings.HasPrefix(t.Url, "http"), strings.HasPrefix(t.Url, "ftp"):
		if t.Path == "" {
			return fmt.Errorf("toolchain.path is empty")
		}

		firstSection := strings.Split(filepath.ToSlash(t.Path), "/")[0]
		t.rootDir = filepath.Join(toolsDir, firstSection)
		t.abspath = filepath.Join(toolsDir, t.Path)
		os.Setenv("PATH", env.JoinPaths("PATH", t.abspath))

	case strings.HasPrefix(t.Url, "file:///"):
		localPath := strings.TrimPrefix(t.Url, "file:///")
		state, err := os.Stat(localPath)
		if err != nil {
			return fmt.Errorf("toolchain.url of %s is not exist", t.Url)
		}

		if state.IsDir() {
			switch t.Name {
			case "msvc":
				localPath = strings.ReplaceAll(localPath, `/`, `\`)
				t.rootDir = localPath
				t.abspath = fmt.Sprintf(`%s\VC\Tools\MSVC\%s\bin\Host%s\x64`, localPath, t.Version, t.arch())

			case "clang-cl":
				localPath = strings.ReplaceAll(localPath, `/`, `\`)
				t.rootDir = localPath
				t.abspath = fmt.Sprintf(`%s\VC\Tools\Llvm\%s\bin`, localPath, t.arch())

			case "clang":
				localPath = strings.ReplaceAll(localPath, `/`, `\`)
				t.rootDir = localPath
				t.abspath = fmt.Sprintf(`%s\VC\Tools\Llvm\%s\bin`, localPath, t.arch())

			default:
				return fmt.Errorf("toolchain.path of %s is not a directory", t.Url)
			}

			os.Setenv("PATH", env.JoinPaths("PATH", t.abspath))
		} else {
			// Even local must be a archive file and path should not be empty.
			if t.Path == "" {
				return fmt.Errorf("toolchain.path is empty")
			}

			// Check if celer supported archive file.
			if !fileio.IsSupportedArchive(localPath) {
				return fmt.Errorf("toolchain.path of %s is not a archive file", t.Url)
			}

			firstSection := strings.Split(filepath.ToSlash(t.Path), "/")[0]
			t.rootDir = filepath.Join(toolsDir, firstSection)
			t.abspath = filepath.Join(toolsDir, t.Path)
			os.Setenv("PATH", env.JoinPaths("PATH", t.abspath))
		}

	default:
		return fmt.Errorf("toolchain.url of %s is not exist", t.Url)
	}

	// Only for Windows MSVC.
	if t.Name == "msvc" || t.Name == "clang" || t.Name == "clang-cl" {
		t.MSVC.VCVars = filepath.Join(t.rootDir, "VC", "Auxiliary", "Build", "vcvarsall.bat")

		// Add MSVC compiler's include and lib paths for Ninja generator.
		if t.Name == "msvc" || t.Name == "clang-cl" {
			msvcInclude := filepath.Join(t.rootDir, "VC", "Tools", "MSVC", t.Version, "include")
			t.MSVC.Includes = append([]string{msvcInclude}, t.MSVC.Includes...)

			msvcLib := filepath.Join(t.rootDir, "VC", "Tools", "MSVC", t.Version, "lib", "x64")
			t.MSVC.Libs = append([]string{msvcLib}, t.MSVC.Libs...)
		}
	}

	return t.validateCMakeVars()
}

func (t *Toolchain) CheckAndRepair() error {
	// Default folder name is the first folder name of archive name,
	// but it can be specified by archive name.
	folderName, _, _ := strings.Cut(filepath.ToSlash(t.Path), "/")
	if t.Archive != "" {
		folderName = fileio.Base(t.Archive)
	}

	// Use archive name as download file name if specified.
	archive := expr.If(t.Archive != "", t.Archive, filepath.Base(t.Url))

	// Check and repair resource.
	toolsDir := filepath.Join(t.ctx.Downloads(), "tools")
	repair := fileio.NewRepair(t.Url, t.ctx.Downloads(), archive, folderName, toolsDir, t.SHA256)
	if err := repair.CheckAndRepair(t.ctx); err != nil {
		return err
	}

	return nil
}

// Detect detect local installed MSVC.
func (t *Toolchain) Detect(toolchainName string) error {
	// In windows, if no toolchain name is specified, use msvc as default.
	t.Name = expr.If(toolchainName == "", "msvc", toolchainName)
	t.SystemName = "Windows"
	t.SystemProcessor = "x86_64"
	t.Host = "x86_64-w64-mingw32"

	// Leave url empty so Validate resolves the installed VS root and toolset
	// version (the newest when no version is pinned).
	if err := t.Validate(); err != nil {
		return err
	}

	if err := t.CheckAndRepair(); err != nil {
		return err
	}

	t.toolchain = toolchains.NewToolchain(t.ctx, t.Name, t.Infos, t.BuildTools, t.BuildFlags)
	return nil
}

// vsInstalls returns every Visual Studio installation that provides the x86/x64
// C++ tools. vswhere prints one installation path per line.
func (t *Toolchain) vsInstalls() ([]string, error) {
	if err := buildtools.CheckTools(t.ctx, "git", "vswhere"); err != nil {
		return nil, fmt.Errorf("vswhere is not available -> %w", err)
	}

	command := "vswhere -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath"
	output, err := cmd.NewExecutor("", command).ExecuteOutput()
	if err != nil {
		return nil, err
	}

	var installs []string
	for _, line := range strings.Split(output, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			installs = append(installs, line)
		}
	}
	return installs, nil
}

// resolveMSVCInstall resolves the Visual Studio root and toolset version for an
// MSVC-family toolchain. When url is empty the root is discovered through
// vswhere; for a local VS url the given root is used. The pinned version is
// matched against the installed toolsets, so a platform can lock a toolset
// version without depending on where Visual Studio is installed.
func (t *Toolchain) resolveMSVCInstall(name string) error {
	if name != "msvc" && name != "clang" && name != "clang-cl" {
		return nil
	}

	var roots []string
	switch {
	case t.Url == "":
		installs, err := t.vsInstalls()
		if err != nil {
			return err
		}
		roots = installs
	case strings.HasPrefix(t.Url, "file:///"):
		root := strings.TrimPrefix(t.Url, "file:///")
		// A local archive (or a missing path) is handled by the main switch.
		if state, err := os.Stat(root); err != nil || !state.IsDir() {
			return nil
		}
		roots = []string{root}
	default:
		// Downloaded toolchains (http/ftp) keep their configured version.
		return nil
	}
	if len(roots) == 0 {
		return fmt.Errorf("no Visual Studio installation with the C++ tools was found")
	}

	if name == "clang" {
		// The LLVM bundled with Visual Studio has no toolset version.
		for _, root := range roots {
			if fileio.PathExists(filepath.Join(root, "VC", "Tools", "Llvm", t.arch(), "bin")) {
				t.Url = "file:///" + root
				t.Version = ""
				return nil
			}
		}
		return fmt.Errorf("no Visual Studio installation with the bundled LLVM was found")
	}

	var (
		bestRoot    string
		bestVersion string
		available   []string
	)
	for _, root := range roots {
		for _, version := range msvcVersions(filepath.Join(root, "VC", "Tools", "MSVC")) {
			available = append(available, fmt.Sprintf("%s (%s)", version, root))
			if !msvcVersionMatches(t.Version, version) {
				continue
			}
			if bestVersion == "" || expr.CompareVersion(version, bestVersion) > 0 {
				bestRoot, bestVersion = root, version
			}
		}
	}
	if bestRoot == "" {
		return fmt.Errorf("no installed MSVC toolset matches version %q, available:\n%s",
			t.Version, strings.Join(available, "\n"))
	}

	t.Url = "file:///" + bestRoot
	t.Version = bestVersion
	return nil
}

func (Toolchain) arch() string {
	switch runtime.GOARCH {
	case "amd64", "arm64":
		return "x64"
	case "386", "arm":
		return "x86"
	default:
		panic("unsupported arch: " + runtime.GOARCH)
	}
}

func (w *WindowsKit) Detect(msvc *context.MSVC) error {
	// Check if installed.
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\WOW6432Node\Microsoft\Microsoft SDKs\Windows\v10.0`,
		registry.QUERY_VALUE,
	)
	if err != nil {
		return fmt.Errorf("microsoft sdk v10.0 not found, make sure you have installed it")
	}
	defer key.Close()

	// Read installed dir.
	w.InstalledDir, _, err = key.GetStringValue("InstallationFolder")
	if err != nil {
		return fmt.Errorf("microsoft sdk v10.0 not found, make sure you have installed it")
	}

	// Read current version.
	version, _, err := key.GetStringValue("ProductVersion")
	if err != nil {
		return fmt.Errorf("cannot read current verson of microsoft sdk v10.0")
	}
	w.Version = w.normalizeVersion(version)

	// Append includes.
	msvc.Includes = append(msvc.Includes, filepath.Join(w.InstalledDir, "include", w.Version, "um"))
	msvc.Includes = append(msvc.Includes, filepath.Join(w.InstalledDir, "include", w.Version, "shared"))
	msvc.Includes = append(msvc.Includes, filepath.Join(w.InstalledDir, "include", w.Version, "ucrt"))

	// Append libs.
	msvc.Libs = append(msvc.Libs, filepath.Join(w.InstalledDir, "lib", w.Version, "um"))
	msvc.Libs = append(msvc.Libs, filepath.Join(w.InstalledDir, "lib", w.Version, "ucrt"))

	// Append bin files.
	binDir := filepath.Join(w.InstalledDir, "bin", w.Version, "x64")
	msvc.MT = filepath.Join(binDir, "mt.exe")
	msvc.RC = filepath.Join(binDir, "rc.exe")

	// Append path.
	os.Setenv("PATH", env.JoinPaths("PATH",
		filepath.Join(w.InstalledDir, "bin", w.Version, "x64"),
		filepath.Join(w.InstalledDir, "bin", "x64"),
		filepath.Join(w.InstalledDir, "Windows Performance Toolkit"),
	))

	return nil
}

// append ".0" as suffix.
func (w WindowsKit) normalizeVersion(version string) string {
	if strings.Count(version, ".") == 2 {
		return version + ".0"
	}
	return version
}

// msvcVersions returns the toolset versions installed under msvcDir.
func msvcVersions(msvcDir string) []string {
	entries, err := os.ReadDir(msvcDir)
	if err != nil {
		return nil
	}

	var versions []string
	for _, entry := range entries {
		if entry.IsDir() {
			versions = append(versions, entry.Name())
		}
	}
	return versions
}

// msvcVersionMatches reports whether the pinned version want matches the
// installed toolset version. "14.50" matches any 14.50.x patch, while a full
// version such as "14.50.35717" must match exactly. An empty want matches any
// installed toolset.
func msvcVersionMatches(versionWant, versionInstalled string) bool {
	versionWant = strings.TrimSpace(versionWant)
	if versionWant == "" || versionWant == versionInstalled {
		return true
	}
	return strings.Count(versionWant, ".") == 1 && strings.HasPrefix(versionInstalled, versionWant+".")
}
