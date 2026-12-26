package buildsystems

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/env"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/logger"
)

type envsBackup struct {
	originalEnvs map[string]string
	modifiedEnvs map[string]bool
}

func (e *envsBackup) backup() {
	e.originalEnvs = make(map[string]string)
	for _, env := range os.Environ() {
		parts := strings.SplitN(env, "=", 2)
		e.originalEnvs[parts[0]] = parts[1]
	}
	e.modifiedEnvs = make(map[string]bool)
}

func (e *envsBackup) rollback() {
	for key := range e.modifiedEnvs {
		if originalValue, exists := e.originalEnvs[key]; exists {
			os.Setenv(key, originalValue)
		} else {
			os.Unsetenv(key)
		}
	}
}

func (e *envsBackup) setenv(key, value string) {
	os.Setenv(key, value)
	e.modifiedEnvs[key] = true
}

func (b *BuildConfig) setupEnvs() {
	b.envBackup.backup()

	// Setup environments if defined.
	toolchain := b.Ctx.Platform().GetToolchain()
	if toolchain != nil {
		toolchain.SetupEnvs()

		// On Windows with MSVC/clang-cl, the system TEMP
		// (%USERPROFILE%\AppData\Local\Temp) may be restricted in sandboxed
		// environments, which breaks MSVC tools (link.exe, MSBuild) that need to
		// create response files and temp directories there. Override TMP/TEMP to
		// a workspace-local writable directory for this port only.
		if runtime.GOOS == "windows" {
			if name := toolchain.GetName(); name == "msvc" || name == "clang-cl" {
				if err := os.MkdirAll(dirs.TmpDir, os.ModePerm); err == nil {
					b.envBackup.setenv("TMP", dirs.TmpDir)
					b.envBackup.setenv("TEMP", dirs.TmpDir)
				}
			}
		}
	}

	// Project-level envs are applied before port-level envs so project-wide
	// defaults apply to every port.
	allEnvs := append(slices.Clone(b.Ctx.Project().GetEnvs()), b.Envs...)

	for _, env := range allEnvs {
		env = strings.TrimSpace(env)

		before, after, ok := strings.Cut(env, "=")
		if !ok {
			logger.Printf(logger.Warning, "invalid environment variable `%s` and is ignored.", env)
			continue
		}

		key := strings.TrimSpace(before)
		currentValue := strings.TrimSpace(after)
		currentValue = b.expandVariables(currentValue)

		switch key {
		case "CPATH", "LIBRARY_PATH", "PATH":
			lastValue := filepath.ToSlash(os.Getenv(key))
			if strings.TrimSpace(lastValue) == "" {
				b.envBackup.setenv(key, currentValue)
			} else {
				b.envBackup.setenv(key, fmt.Sprintf("%s%s%s", currentValue, string(os.PathListSeparator), lastValue))
			}

		case "CFLAGS", "CXXFLAGS", "LDFLAGS", "CPPFLAGS":
			// celer can wrap CFLAGS, CXXFLAGS and CPPFLAGS automatically, so we need to remove them.
			currentValue = strings.ReplaceAll(currentValue, "${CFLAGS}", "")
			currentValue = strings.ReplaceAll(currentValue, "${CXXFLAGS}", "")
			currentValue = strings.ReplaceAll(currentValue, "${CPPFLAGS}", "")
			currentValue = strings.ReplaceAll(currentValue, "${LDFLAGS}", "")

			if strings.HasPrefix(currentValue, "-I") ||
				strings.HasPrefix(currentValue, "-isystem") ||
				strings.HasPrefix(currentValue, "-L") {
				logger.PrintWarning("In %s set env %q with %q use `include_dirs` and `lib_dirs` is suggested.",
					b.PortConfig.nameVersion(), "CFLAGS/CXXFLAGS/LDFLAGS",
					"flags like -I, -isystem and -L' is deprecated")
			}

			lastValue := filepath.ToSlash(os.Getenv(key))
			if strings.TrimSpace(lastValue) == "" {
				b.envBackup.setenv(key, strings.TrimSpace(currentValue))
			} else {
				b.envBackup.setenv(key, fmt.Sprintf("%s %s", lastValue, currentValue))
			}

		default:
			b.envBackup.setenv(key, currentValue)
		}
	}

	// Let binaries built by celer locate their sibling libraries through the
	// $ORIGIN rpath in both the staging (<...>/{bin,lib}) and installed
	// (<prefix>/{bin,lib}) layouts.
	if b.buildSystem.Name() != "cmake" {
		toolchain := b.Ctx.Platform().GetToolchain()
		if strings.ToLower(toolchain.GetSystemName()) == "linux" && runtime.GOOS == "linux" {
			rpaths := []string{
				"-Wl,-rpath=\\$$ORIGIN/../lib",
				"-Wl,-rpath=\\$$ORIGIN/../lib64",
				// This allows libraries in <prefix>/lib can be resolved by "lib/pythonX/site-packages".
				"-Wl,-rpath=\\$$ORIGIN/../..",
			}

			// Host makefile builds run freshly built binaries before install (e.g. CPython's
			// import self-check), so let them find host deps in the dev staging lib dir.
			if b.buildSystem.Name() == "makefiles" && (b.DevDep || b.HostDev) {
				devLibDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir, "lib")
				rpaths = append(rpaths, "-Wl,-rpath="+filepath.ToSlash(devLibDir))
			}

			b.envBackup.setenv("LDFLAGS", env.JoinSpace(append(rpaths, os.Getenv("LDFLAGS"))...))
		}

		devTargetDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.HostName+"-dev")

		// Set ACLOCAL_PATH for aclocal to find third-party m4 files
		// (e.g. libtool.m4 from libtool, xorg-macros.m4 from macros).
		aclocalDir := filepath.Join(devTargetDir, "share", "aclocal")
		if fileio.PathExists(aclocalDir) {
			aclocalDirs := env.JoinPaths("ACLOCAL_PATH", aclocalDir)
			b.envBackup.setenv("ACLOCAL_PATH", fileio.ToCygpath(aclocalDirs))
			if runtime.GOOS == "windows" {
				// bash -lc sources MSYS2's /etc/profile, which overwrites ACLOCAL_PATH.
				// Pass the include directory through ACLOCAL instead; autoreconf honors it.
				b.envBackup.setenv("ACLOCAL", "aclocal -I"+fileio.ToCygpath(aclocalDir))
			}
		}

		// Set AUTOCONF for automake's macro tracing.
		// automake uses $ENV{AUTOCONF} || ':' to trace macros, and the default ':'
		// produces no output, causing "no proper invocation of AM_INIT_AUTOMAKE" errors.
		// Only set when not explicitly configured (e.g. AUTOCONF=: in port.toml to skip
		// regenerating shipped files).
		autoconfBin := filepath.Join(devTargetDir, "bin", "autoconf")
		if os.Getenv("AUTOCONF") == "" && fileio.PathExists(autoconfBin) {
			b.envBackup.setenv("AUTOCONF", autoconfBin)
		}

		// autom4te embeds an absolute M4 path at configure time (often under a
		// per-build staging dir). Override with the staging m4 so
		// prepared autoconf packages stay relocatable across unique tmp dirs.
		m4Bin := filepath.Join(devTargetDir, "bin", "m4")
		if runtime.GOOS == "windows" {
			m4Bin += ".exe"
		}
		if os.Getenv("M4") == "" && fileio.PathExists(m4Bin) {
			b.envBackup.setenv("M4", m4Bin)
		}

		// Expose dev/bin and python venv bin to PATH.
		venvBin := filepath.Join(dirs.PythonUserBase, "bin")
		if fileio.PathExists(venvBin) {
			b.envBackup.setenv("PATH", env.JoinPaths("PATH", venvBin))
		}

		// Expose host-side dev tools to PATH.
		b.envBackup.setenv("PATH", env.JoinPaths("PATH", filepath.Join(devTargetDir, "bin")))

		b.setLanguageStandard() // C/C++ standard.
		b.setEnvFlags()         // Set CFLGAGS/CXXFLAGS/LDFLAGS.
		b.setupPkgConfig()      // Setup pkg-config.
		b.setupPythonEnvs()     // Expost PYTHONUSERBASE and PYTHONPATH for Python.
	} else if b.ApplyEnvs || b.hasPythonBuildTool() {
		// Set(ENV{PYTHONPATH}) in toolchain_file.cmake only reaches the configure process,
		// not `cmake --build` process. Ports that run python build tools from generated
		// build rules need PYTHONPATH in the real build process, whether or not apply_envs is set.
		b.setupPythonEnvs() // Expost PYTHONUSERBASE and PYTHONPATH for Python.
	}

	// Native target builds can run the target-dependency binaries on the host.
	// Put their bin directory on PATH so tools such as qmake are discoverable.
	sameProcessor := expr.FormatProcessor(toolchain.GetSystemProcessor()) == expr.FormatProcessor(runtime.GOARCH)
	if !b.DevDep && !b.HostDev && toolchain != nil && sameProcessor {
		targetBin := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir, "bin")
		if fileio.PathExists(targetBin) {
			b.envBackup.setenv("PATH", env.JoinPaths("PATH", targetBin))
		}
	}

	// Set QNX environments only when toolchain is qcc.
	b.setupQNXEnvs()
}

func (b BuildConfig) setupPkgConfig() {
	var (
		configPaths   []string
		configLibDirs []string
		pathDivider   string
		sysrootDir    string
	)

	rootfs := b.Ctx.Platform().GetRootFS()
	targetDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir)
	hostBuild := b.DevDep || b.HostDev

	switch runtime.GOOS {
	case "windows":
		if b.buildSystem.Name() == "meson" || b.buildSystem.Name() == "b2" {
			// For meson in windows, we use windows version pkgconf,
			// so we need to provider with windows format path.
			configPaths = []string{
				filepath.Join(targetDir, "lib", "pkgconfig"),
				filepath.Join(targetDir, "share", "pkgconfig"),
			}

			sysrootDir = targetDir
			pathDivider = ";"
		} else {
			configPaths = []string{
				fileio.ToCygpath(filepath.Join(targetDir, "lib", "pkgconfig")),
				fileio.ToCygpath(filepath.Join(targetDir, "share", "pkgconfig")),
			}

			sysrootDir = fileio.ToCygpath(targetDir)
			pathDivider = ":"
		}

	case "linux":
		// Pkg config paths and sysroot dir.
		if rootfs != nil && !hostBuild {
			sysrootDir = rootfs.GetAbsDir()

			// PKG_CONFIG related.
			for _, configPath := range rootfs.GetPkgConfigPath() {
				configLibDirs = append(configLibDirs, filepath.Join(sysrootDir, configPath))
			}

			pathDivider = ":"

			// Prepend pkgconfig with the actual staging dir (not the sysroot symlink) to prioritize it.
			configPaths = append([]string{
				filepath.Join(targetDir, "lib", "pkgconfig"),
				filepath.Join(targetDir, "share", "pkgconfig"),
			}, configPaths...)
		} else {
			configPaths = []string{
				filepath.Join(targetDir, "lib", "pkgconfig"),
				filepath.Join(targetDir, "share", "pkgconfig"),
			}

			// In this case, there is no rootfs and the pc prefix would be `/`,
			// to make sure pkgconf can work, we need to create a virtual rootfs for pkgconf.
			sysrootDir = dirs.WorkspaceDir
			pathDivider = ":"
		}
	}

	// Set merged pkgconfig envs.
	if len(configLibDirs) > 0 {
		b.envBackup.setenv("PKG_CONFIG_LIBDIR", strings.Join(configLibDirs, pathDivider))
	}
	b.envBackup.setenv("PKG_CONFIG_PATH", strings.Join(configPaths, pathDivider))
}

func (b BuildConfig) setupPythonEnvs() {
	// Ensure PYTHONUSERBASE for pip.
	b.envBackup.setenv("PYTHONUSERBASE", dirs.PythonUserBase)

	// Set PYTHONPATH so build-time Python scripts can find packages in the
	// venv, the staging dir and the package dir.
	if buildtools.PythonTool != nil {
		sitePackage := buildtools.PythonTool.SitePackagesDir()
		devTargetDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.HostName+"-dev")
		paths := []string{
			filepath.Join(buildtools.PythonTool.VenvDir(), sitePackage),
			filepath.Join(filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir), sitePackage),
			// ROS2 (colcon) compiles and installs incrementally, so it also
			// needs to find already-built modules in the package dir.
			filepath.Join(b.PortConfig.PackageDir, sitePackage),
			// Host-side dev dependencies are built for the build machine, and
			// build-time scripts run on that machine too.
			filepath.Join(devTargetDir, sitePackage),
		}
		b.envBackup.setenv("PYTHONPATH", env.JoinPaths("PYTHONPATH", paths...))
	}
}

func (b BuildConfig) setupQNXEnvs() {
	toolchain := b.Ctx.Platform().GetToolchain()
	if toolchain.GetName() != "qcc" {
		return
	}

	qnxEnvs, err := toolchains.ReadQNXEnvs(toolchain)
	if err != nil {
		logger.PrintWarning("Failed to read QNX envs from qnxsdp-env.sh: %v.", err)
		return
	}

	// Apply QNX_HOST and QNX_TARGET from the script.
	if host, ok := qnxEnvs["QNX_HOST"]; ok && host != "" {
		b.envBackup.setenv("QNX_HOST", host)
	}
	if target, ok := qnxEnvs["QNX_TARGET"]; ok && target != "" {
		b.envBackup.setenv("QNX_TARGET", target)
	}

	// Apply MAKEFLAGS (sets include paths for QNX kernel headers).
	if makeflags, ok := qnxEnvs["MAKEFLAGS"]; ok && makeflags != "" {
		b.envBackup.setenv("MAKEFLAGS", makeflags)
	}

	// Apply PYTHONDONTWRITEBYTECODE (prevents Python from creating .pyc files
	// in the read-only SDP installation).
	if pyflag, ok := qnxEnvs["PYTHONDONTWRITEBYTECODE"]; ok && pyflag != "" {
		b.envBackup.setenv("PYTHONDONTWRITEBYTECODE", pyflag)
	}

	// Apply PATH: the script prepends QNX_HOST/usr/bin, QNX_CONFIGURATION/bin,
	// jre/bin, and host/common/bin to the existing PATH.
	if scriptPath, ok := qnxEnvs["PATH"]; ok && scriptPath != "" {
		qnxPathParts := strings.Split(scriptPath, string(os.PathListSeparator))
		b.envBackup.setenv("PATH", env.JoinPaths("PATH", qnxPathParts...))
	}

	// Apply compiler flags from the toolchain configuration (cflags/cxxflags).
	for _, flag := range toolchain.GetCFlags() {
		b.envBackup.setenv("CFLAGS", env.JoinSpace(flag, os.Getenv("CFLAGS")))
	}
	for _, flag := range toolchain.GetCXXFlags() {
		b.envBackup.setenv("CXXFLAGS", env.JoinSpace(flag, os.Getenv("CXXFLAGS")))
	}
}

func (b *BuildConfig) setLanguageStandard() {
	toolchain := b.Ctx.Platform().GetToolchain()

	// Set C standard.
	cstandard := expr.If(b.CStandard != "", b.CStandard, toolchain.GetCStandard())
	if cstandard != "" {
		var cflag string
		switch toolchain.GetName() {
		case "gcc", "clang", "qcc":
			cflag = "-std=gnu" + strings.TrimPrefix(cstandard, "c")

		case "msvc", "clang-cl":
			cflag = "/std:" + cstandard

		default:
			panic("unsupported toolchain: " + toolchain.GetName())
		}

		b.envBackup.setenv("CFLAGS", env.JoinSpace(cflag, os.Getenv("CFLAGS")))
	}

	// Set C++ standard.
	cxxstandard := expr.If(b.CXXStandard != "", b.CXXStandard, toolchain.GetCXXStandard())
	if cxxstandard != "" {
		var cxxflag string
		switch toolchain.GetName() {
		case "gcc", "clang", "qcc":
			cxxflag = "-std=" + cxxstandard

		case "msvc", "clang-cl":
			cxxflag = "/std:" + cxxstandard

		default:
			panic("unsupported toolchain: " + toolchain.GetName())
		}

		b.envBackup.setenv("CXXFLAGS", env.JoinSpace(cxxflag, os.Getenv("CXXFLAGS")))
	}
}

func (b *BuildConfig) setEnvFlags() {
	rootfs := b.Ctx.Platform().GetRootFS()
	targetDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir)
	hostBuild := b.DevDep || b.HostDev

	// sysroot and tmp dir.
	if rootfs != nil && !hostBuild {
		// Set sysroot.
		sysrootDir := rootfs.GetAbsDir()
		b.envBackup.setenv("SYSROOT", sysrootDir)

		// Update CFLAGS/CXXFLAGS/LDFLAGS
		b.appendIncludeDir(filepath.Join(targetDir, "include"))
		b.appendLibDir(filepath.Join(targetDir, "lib"))

		// Port-level "include_dirs/lib_dirs" are applied before the sysroot dirs,
		// so explicit port configuration overrides the libraries shipped in the sysroot.
		b.appendPortDirs()

		// Add sysroot include dirs.
		for _, item := range rootfs.GetIncludeDirs() {
			includeDir := filepath.Join(sysrootDir, item)
			b.appendSystemIncludeDir(includeDir)
		}

		// Add sysroot lib dirs.
		for _, item := range rootfs.GetLibDirs() {
			libDir := filepath.Join(sysrootDir, item)
			if fileio.PathExists(libDir) {
				b.appendLibDir(libDir)
			}
		}
	} else {
		// Update CFLAGS/CXXFLAGS/LDFLAGS
		b.appendIncludeDir(filepath.Join(targetDir, "include"))
		b.appendLibDir(filepath.Join(targetDir, "lib"))
		b.appendPortDirs()
	}
}

func (b *BuildConfig) appendPortDirs() {
	for _, includeDir := range b.IncludeDirs {
		includeDir = b.ExprVars.Expand(includeDir)
		b.appendIncludeDir(includeDir)
	}
	for _, libDir := range b.LibDirs {
		libDir = b.ExprVars.Expand(libDir)
		b.appendLibDir(libDir)
	}
}

func (b *BuildConfig) rollbackEnvs() {
	b.envBackup.rollback()
}

func (b *BuildConfig) hasPythonBuildTool() bool {
	for _, tool := range b.BuildTools {
		tool = strings.TrimSpace(tool)
		if strings.HasPrefix(tool, "python3:") || strings.HasPrefix(tool, "python:") {
			return true
		}
	}
	return false
}

func (b *BuildConfig) appendIncludeDir(includeDir string) {
	// Windows: MSVC/Clang-cl ------------------------------ Linux: GCC/Clang
	// INCLUDE=xxx\include;%INCLUDE%  ---------------------- -isystem "xxx\include"
	// CL=/external:anglebrackets /external:W0 %CL% -------- -isystem "xxx\include"

	// Toolchain may throw error if include dir not exists.
	if !fileio.PathExists(includeDir) {
		return
	}

	toolchain := b.Ctx.Platform().GetToolchain()
	switch toolchain.GetName() {
	case "gcc", "clang", "qcc":
		cflags := strings.Fields(os.Getenv("CFLAGS"))
		cxxflags := strings.Fields(os.Getenv("CXXFLAGS"))
		cppflags := strings.Fields(os.Getenv("CPPFLAGS"))

		// Check if this is a dependency include dir (tmp/celer/staging-xxx/include) - if so, prepend it.
		targetDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir)
		isDepsIncludeDir := strings.Contains(includeDir, targetDir)

		// Append include dir if not exists.
		// Prepend dependency include dir flags to prioritize them.
		includeFlag := "-isystem" + includeDir
		var newAppended = false
		if !slices.Contains(cflags, includeFlag) {
			if isDepsIncludeDir {
				cflags = append([]string{includeFlag}, cflags...)
			} else {
				cflags = append(cflags, includeFlag)
			}
			newAppended = true
		}
		if !slices.Contains(cxxflags, includeFlag) {
			if isDepsIncludeDir {
				cxxflags = append([]string{includeFlag}, cxxflags...)
			} else {
				cxxflags = append(cxxflags, includeFlag)
			}
			newAppended = true
		}
		if !slices.Contains(cppflags, includeFlag) {
			if isDepsIncludeDir {
				cppflags = append([]string{includeFlag}, cppflags...)
			} else {
				cppflags = append(cppflags, includeFlag)
			}
			newAppended = true
		}

		// Update environment variable with modified flags.
		if newAppended {
			b.envBackup.setenv("CFLAGS", strings.Join(cflags, " "))
			b.envBackup.setenv("CPPFLAGS", strings.Join(cppflags, " "))
			b.envBackup.setenv("CXXFLAGS", strings.Join(cxxflags, " "))
		}

	case "msvc", "clang-cl":
		// Append include dir if not exists.
		includes := strings.Fields(os.Getenv("INCLUDE"))
		if !slices.Contains(includes, includeDir) {
			includes = append(includes, includeDir)
			b.envBackup.setenv("INCLUDE", strings.Join(includes, ";"))
		}

		// Avoid warning by setting "CL=/external:anglebrackets /external:W0 %CL%"
		cl := strings.Fields(os.Getenv("CL"))
		if !slices.Contains(cl, "/external:anglebrackets") {
			cl = append(cl, "/external:anglebrackets")
			b.envBackup.setenv("CL", strings.Join(cl, " "))
		}

		// Below setting seems cannot work, it seems that MSVC use "/external:W3" by default,
		// and we cannot change it.
		if !slices.Contains(cl, "/external:W0") {
			cl = append(cl, "/external:W0")
			b.envBackup.setenv("CL", strings.Join(cl, " "))
		}

	default:
		panic("unsupported toolchain: " + toolchain.GetName())
	}
}

func (b *BuildConfig) appendSystemIncludeDir(includeDir string) {
	// Toolchain may throw error if include dir not exists.
	if !fileio.PathExists(includeDir) {
		return
	}

	toolchain := b.Ctx.Platform().GetToolchain()
	switch toolchain.GetName() {
	case "gcc", "clang", "qcc":
		cflags := strings.Fields(os.Getenv("CFLAGS"))
		cxxflags := strings.Fields(os.Getenv("CXXFLAGS"))
		cppflags := strings.Fields(os.Getenv("CPPFLAGS"))

		includeFlag := "-idirafter" + includeDir
		var newAppended = false
		if !slices.Contains(cflags, includeFlag) {
			cflags = append(cflags, includeFlag)
			newAppended = true
		}
		if !slices.Contains(cxxflags, includeFlag) {
			cxxflags = append(cxxflags, includeFlag)
			newAppended = true
		}
		if !slices.Contains(cppflags, includeFlag) {
			cppflags = append(cppflags, includeFlag)
			newAppended = true
		}

		// Update environment variable with modified flags.
		if newAppended {
			b.envBackup.setenv("CFLAGS", strings.Join(cflags, " "))
			b.envBackup.setenv("CPPFLAGS", strings.Join(cppflags, " "))
			b.envBackup.setenv("CXXFLAGS", strings.Join(cxxflags, " "))
		}

	default:
		// MSVC/clang-cl have no -idirafter equivalent.
		b.appendIncludeDir(includeDir)
	}
}

func (b *BuildConfig) appendLibDir(libDir string) {
	// Windows: MSVC/Clang-cl ----------- Linux: GCC/Clang
	// LIB=xxx\lib;%LIB% ---------------- -L "xxx/lib"
	// LINK=mylib.lib %LINK% ------------ -l "mylib"

	toolchain := b.Ctx.Platform().GetToolchain()
	switch toolchain.GetName() {
	case "gcc", "clang", "qcc":
		ldflags := os.Getenv("LDFLAGS")
		parts := strings.Fields(ldflags)

		// -L flag: used to specify the directory that libraries looking for directly.
		linkFlag := "-L" + libDir

		// -Wl,-rpath-link, used to specify the directory that libraries looking for indirectly.
		rpathlinkFlag := "-Wl,-rpath-link," + libDir

		// Check if this is a dependency lib dir (tmp/celer/staging-xxx/lib) - if so, prepend it.
		targetDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir)
		isDepsLibDir := strings.Contains(libDir, targetDir)

		// Prepend dependency lib dir flags to prioritize them.
		var newAppended = false
		if !slices.Contains(parts, linkFlag) {
			if isDepsLibDir {
				parts = append([]string{linkFlag}, parts...)
			} else {
				parts = append(parts, linkFlag)
			}
			newAppended = true
		}
		if !slices.Contains(parts, rpathlinkFlag) {
			if isDepsLibDir {
				parts = append([]string{rpathlinkFlag}, parts...)
			} else {
				parts = append(parts, rpathlinkFlag)
			}
			newAppended = true
		}

		// Update environment variable with modified flags.
		if newAppended {
			b.envBackup.setenv("LDFLAGS", strings.Join(parts, " "))
		}

	case "msvc", "clang-cl":
		libs := os.Getenv("LIB")
		parts := strings.Fields(libs)

		if !slices.Contains(parts, libDir) {
			parts = append(parts, libDir)
			b.envBackup.setenv("LIB", strings.Join(parts, ";"))
		}

	default:
		panic("unsupported toolchain: " + toolchain.GetName())
	}
}
