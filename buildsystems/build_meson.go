package buildsystems

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/env"
	"github.com/celer-pkg/celer/internal/fileio"
)

func NewMeson(config *BuildConfig) *meson {
	return &meson{
		BuildConfig: config,
		buildSystem: config.BuildSystem,
	}
}

type meson struct {
	*BuildConfig
	buildSystem string
	msvcEnvs    map[string]string
}

func (meson) Name() string {
	return "meson"
}

func (m meson) CheckTools() []string {
	tools := m.defaultBuildTools()
	tools = append(tools, "ninja")

	// Add build tools dynamically.
	switch runtime.GOOS {
	case "windows":
		tools = append(tools,
			"python3",
			"python3:"+m.buildSystem,
		)
	case "linux":
		tools = append(tools, "python3:"+m.buildSystem)
	}

	return tools
}

func (m *meson) preConfigure() error {
	toolchain := m.Ctx.Platform().GetToolchain()

	// For MSVC build, we need to set PATH, INCLUDE and LIB env vars.
	if runtime.GOOS == "windows" {
		if toolchain.GetName() == "msvc" || toolchain.GetName() == "clang-cl" {
			msvcEnvs, err := toolchains.ReadMSVCEnvs(toolchain)
			if err != nil {
				return err
			}
			m.msvcEnvs = msvcEnvs

			msvcPaths := strings.Split(msvcEnvs["PATH"], string(os.PathListSeparator))
			mergedPath := env.JoinPaths("PATH", msvcPaths...)

			m.envBackup.setenv("PATH", mergedPath)
			m.envBackup.setenv("INCLUDE", msvcEnvs["INCLUDE"])
			m.envBackup.setenv("LIB", msvcEnvs["LIB"])
		}
	}

	return nil
}

func (m meson) configureOptions() ([]string, error) {
	var options = slices.Clone(m.Options)

	// Set build type.
	if m.DevDep {
		options = append(options, "--buildtype=release")
	} else {
		switch m.BuildType {
		case "release":
			options = append(options, "--buildtype=release")
		case "debug":
			options = append(options, "--buildtype=debug")
		case "relwithdebinfo":
			options = append(options, "--buildtype=debugoptimized")
		case "minsizerel":
			options = append(options, "--buildtype=minsize")
		default:
			options = append(options, "--buildtype=plain")
		}
	}

	// Set install library output dir as "dir" always.
	options = append(options, "-Dlibdir=lib")

	// Set build library type(remove user defined first).
	options = slices.DeleteFunc(options, func(element string) bool {
		return strings.HasPrefix(element, "--default-library=")
	})
	libraryType := m.BuildConfig.buildLibraryType()
	switch {
	case libraryType.shared && libraryType.static:
		options = append(options, "--default-library=both")
	case libraryType.static:
		options = append(options, "--default-library=static")
	default:
		options = append(options, "--default-library=shared")
	}

	// Set install dir.
	options = append(options, "--prefix="+m.PortConfig.PackageDir)

	// Disable subprojects and must specified them by dependencies.
	options = append(options, "--wrap-mode=nofallback")

	// Replace placeholders.
	for index, value := range options {
		options[index] = m.expandVariables(value)
	}

	return options, nil
}

func (m meson) configured() bool {
	// Staged deps live in a temp dir for each build. This dir is deleted after install.
	// So if the port has deps, any leftover build.ninja will always point to a deleted dir.
	if len(m.Dependencies) > 0 || len(m.DevDependencies) > 0 {
		return false
	}
	buildFile := filepath.Join(m.PortConfig.BuildDir, "build.ninja")
	return fileio.PathExists(m.PortConfig.RepoDir) && fileio.PathExists(buildFile)
}

func (m meson) Configure(options []string) error {
	toolchain := m.Ctx.Platform().GetToolchain()
	rootfs := m.Ctx.Platform().GetRootFS()

	// Host-side dev dependencies must not inherit the target toolchain's
	// CC/CXX/AR/... from previously built cross packages. Otherwise Meson
	// may lock onto a target compiler (for example aarch64-linux-gnu-g++) and
	// produce an un-runnable host tool inside x86_64-linux-dev.
	if m.DevDep && (toolchain.GetName() != "msvc" && toolchain.GetName() != "clang-cli") {
		toolchain.ClearEnvs()
	} else {
		toolchain.SetEnvs(rootfs, m.Name(), m.Envs)
	}

	// Create build dir if not exists.
	if err := os.MkdirAll(m.PortConfig.BuildDir, os.ModePerm); err != nil {
		return err
	}

	// Assemble command.
	var command string
	joinedArgs := strings.Join(options, " ")

	if m.DevDep || m.HostDev {
		// For dev dependencies: native compilation (build_machine == host_machine).
		// Use native_file.toml instead of cross_file.toml.
		nativeFile, err := m.generateNativeFile()
		if err != nil {
			return fmt.Errorf("generate native_file.toml for meson -> %w", err)
		}
		command = fmt.Sprintf("meson setup %s %s --native-file %s",
			m.PortConfig.BuildDir, joinedArgs, nativeFile)
	} else {
		// For regular dependencies: cross compilation (build_machine != host_machine).
		// Use cross_file.toml for host machine, and native_file.toml for build-time tools.
		crossFile, err := m.generateCrossFile(toolchain, rootfs, m.Ctx.CCacheEnabled())
		if err != nil {
			return fmt.Errorf("generate cross_file.toml for meson -> %w", err)
		}

		// Generate native file for build machine dependencies (e.g., wayland-scanner).
		// This is needed because meson may not properly use pkg_config_path from cross file.
		nativeFile, err := m.generateNativeFile()
		if err != nil {
			return fmt.Errorf("generate native_file.toml for meson -> %w", err)
		}

		command = fmt.Sprintf("meson setup %s %s --cross-file %s --native-file %s",
			m.PortConfig.BuildDir, joinedArgs, crossFile, nativeFile)
	}

	// Execute configure.
	title := fmt.Sprintf("[configure %s]", m.PortConfig.nameVersion())
	executor := m.newExecutor(title, command)
	executor.SetLogPath(m.GetLogPath("configure"))
	executor.SetWorkDir(m.PortConfig.SrcDir)
	if err := executor.Execute(); err != nil {
		return err
	}

	return nil
}

func (m meson) Build(options []string) error {
	// Assemble command.
	command := fmt.Sprintf("meson compile -C %s -j %d", m.PortConfig.BuildDir, m.PortConfig.Jobs)

	// Execute build.
	title := fmt.Sprintf("[build %s]", m.PortConfig.nameVersion())
	executor := m.newExecutor(title, command)
	executor.SetLogPath(m.GetLogPath("build"))
	executor.SetWorkDir(m.PortConfig.BuildDir)
	if err := executor.Execute(); err != nil {
		return err
	}

	return nil
}

func (m meson) Install(options []string) error {
	// Assemble command.
	command := fmt.Sprintf("meson install -C %s", m.PortConfig.BuildDir)

	// Execute install.
	title := fmt.Sprintf("[install %s]", m.PortConfig.nameVersion())
	executor := m.newExecutor(title, command)
	executor.SetLogPath(m.GetLogPath("install"))
	if err := executor.Execute(); err != nil {
		return err
	}

	return nil
}

func (m meson) generateCrossFile(toolchain context.Toolchain, rootfs context.RootFS, ccacheEnabled bool) (string, error) {
	var buffers bytes.Buffer

	fmt.Fprintf(&buffers, "[build_machine]\n")
	fmt.Fprintf(&buffers, "system = '%s'\n", strings.ToLower(runtime.GOOS))
	fmt.Fprintf(&buffers, "cpu_family = '%s'\n", "x86_64")
	fmt.Fprintf(&buffers, "cpu = '%s'\n", "x86_64")
	fmt.Fprintf(&buffers, "endian = 'little'\n\n")

	fmt.Fprintf(&buffers, "[host_machine]\n")
	fmt.Fprintf(&buffers, "system = '%s'\n", strings.ToLower(toolchain.GetSystemName()))
	fmt.Fprintf(&buffers, "cpu_family = '%s'\n", toolchain.GetSystemProcessor())
	fmt.Fprintf(&buffers, "cpu = '%s'\n", toolchain.GetSystemProcessor())
	fmt.Fprintf(&buffers, "endian = 'little'\n")

	fmt.Fprintf(&buffers, "\n[binaries]\n")

	// For host machine and target compilation.
	targetDir := filepath.Join(m.PortConfig.StagingDir, m.PortConfig.LibraryDir)
	devTargetDir := filepath.Join(m.PortConfig.StagingDir, m.PortConfig.HostName+"-dev")
	pkgconfPath := filepath.Join(devTargetDir, "bin", "pkgconf")
	if fileio.PathExists(pkgconfPath) && m.PortConfig.LibName != "pkgconf" {
		fmt.Fprintf(&buffers, "pkgconfig = '%s'\n", filepath.ToSlash(pkgconfPath))
		fmt.Fprintf(&buffers, "pkg-config = '%s'\n", filepath.ToSlash(pkgconfPath))
		fmt.Fprintf(&buffers, "host_pkgconfig = '%s'\n", filepath.ToSlash(pkgconfPath))
		fmt.Fprintf(&buffers, "host_pkg-config = '%s'\n", filepath.ToSlash(pkgconfPath))
	}

	buffers.WriteString("cmake = 'cmake'\n")

	pythonPath, err := m.pythonPath()
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&buffers, "python = '%s'\n", filepath.ToSlash(pythonPath))

	if ccacheEnabled {
		fmt.Fprintf(&buffers, "c = ['ccache', '%s']\n", toolchain.GetCC())
		fmt.Fprintf(&buffers, "cpp = ['ccache', '%s']\n", toolchain.GetCXX())
	} else {
		fmt.Fprintf(&buffers, "c = '%s'\n", toolchain.GetCC())
		fmt.Fprintf(&buffers, "cpp = '%s'\n", toolchain.GetCXX())
	}

	if toolchain.GetFC() != "" {
		fmt.Fprintf(&buffers, "fc = '%s'\n", toolchain.GetFC())
	}
	if toolchain.GetRANLIB() != "" {
		fmt.Fprintf(&buffers, "ranlib = '%s'\n", toolchain.GetRANLIB())
	}
	if toolchain.GetAR() != "" {
		fmt.Fprintf(&buffers, "ar = '%s'\n", toolchain.GetAR())
	}
	if toolchain.GetLD() != "" {
		fmt.Fprintf(&buffers, "ld = '%s'\n", toolchain.GetLD())
	}
	if toolchain.GetNM() != "" {
		fmt.Fprintf(&buffers, "nm = '%s'\n", toolchain.GetNM())
	}
	if toolchain.GetOBJDUMP() != "" {
		fmt.Fprintf(&buffers, "objdump = '%s'\n", toolchain.GetOBJDUMP())
	}
	if toolchain.GetSTRIP() != "" {
		fmt.Fprintf(&buffers, "strip = '%s'\n", toolchain.GetSTRIP())
	}

	buffers.WriteString("\n[properties]\n")
	buffers.WriteString("cross_file = 'true'\n")

	var (
		includeArgs []string
		linkArgs    []string
		sysrootDir  string
	)

	// Set sysroot path for cross-compilation.
	if rootfs != nil {
		sysrootDir = rootfs.GetAbsDir()

		// Set CMAKE_PREFIX_PATH for CMake-based dependency detection,
		// This prevents CMake from finding host system libraries.
		cmakePrefixPaths := []string{filepath.ToSlash(targetDir)}
		for _, libDir := range rootfs.GetLibDirs() {
			cmakePrefixPaths = append(cmakePrefixPaths, filepath.ToSlash(filepath.Join(sysrootDir, libDir)))
		}
		quotedPrefixPaths := make([]string, 0, len(cmakePrefixPaths))
		for _, prefixPath := range cmakePrefixPaths {
			quotedPrefixPaths = append(quotedPrefixPaths, fmt.Sprintf("'%s'", prefixPath))
		}
		fmt.Fprintf(&buffers, "cmake_prefix_path = [%s]\n", strings.Join(quotedPrefixPaths, ",\n  "))

		// Add --sysroot to compiler and linker args.
		sysrootArg := fmt.Sprintf("'--sysroot=%s'", sysrootDir)
		includeArgs = append(includeArgs, sysrootArg)
		linkArgs = append(linkArgs, sysrootArg)

		// clang cross-compile runtime flags.
		rtFlags := toolchain.RuntimeFlags()
		for _, flag := range rtFlags {
			includeArgs = append(includeArgs, fmt.Sprintf("'%s'", flag))
			linkArgs = append(linkArgs, fmt.Sprintf("'%s'", flag))
		}
	}

	// This allows the bin to locate the libraries in the relative lib dir.
	switch runtime.GOOS {
	case "linux":
		toolchainName := toolchain.GetName()
		if toolchainName == "gcc" || toolchainName == "clang" || toolchainName == "qcc" {
			linkArgs = append(linkArgs, "'-Wl,-rpath=$ORIGIN/../lib'")
			linkArgs = append(linkArgs, "'-Wl,-rpath=$ORIGIN/../lib64'")
			// This allows libraries in <prefix>/lib can be resolves by lib/pythonX/site-packages.
			linkArgs = append(linkArgs, "'-Wl,-rpath=$ORIGIN/../..'")
		}
	case "darwin":
		// TODO: it may supported in the future for darwin.
	}

	// Allow meson to locate libraries of dependencies FIRST (before sysroot).
	m.appendIncludeArgs(&includeArgs, filepath.Join(targetDir, "include"))
	m.appendLinkArgs(&linkArgs, filepath.Join(targetDir, "lib"))

	if rootfs != nil {
		for _, item := range rootfs.GetIncludeDirs() {
			includeDir := filepath.Join(sysrootDir, item)
			includeDir = filepath.ToSlash(includeDir)
			m.appendSystemIncludeArgs(&includeArgs, includeDir)
		}

		for _, item := range rootfs.GetLibDirs() {
			libDir := filepath.Join(sysrootDir, item)
			libDir = filepath.ToSlash(libDir)
			m.appendLinkArgs(&linkArgs, libDir)
		}
	}

	// Allow meson to locate libraries of MSVC.
	if runtime.GOOS == "windows" && (toolchain.GetName() == "msvc" || toolchain.GetName() == "clang-cl") {
		// Expose MSVC includes and libs.
		msvcIncludes := strings.SplitSeq(m.msvcEnvs["INCLUDE"], ";")
		msvcLibs := strings.SplitSeq(m.msvcEnvs["LIB"], ";")
		for include := range msvcIncludes {
			m.appendIncludeArgs(&includeArgs, include)
		}
		for lib := range msvcLibs {
			m.appendLinkArgs(&linkArgs, lib)
		}

		// Expose WindowsKit includes and libs.
		for _, include := range toolchain.GetMSVC().Includes {
			m.appendIncludeArgs(&includeArgs, include)
		}
		for _, lib := range toolchain.GetMSVC().Libs {
			m.appendLinkArgs(&linkArgs, lib)
		}
	}

	// Parse CFLAGS and CXXFLAGS from envs.
	var cflags, cxxflags []string
	for _, env := range m.Envs {
		if after, ok := strings.CutPrefix(env, "CFLAGS="); ok {
			flagStr := after
			flagStr = m.expandVariables(flagStr)
			if flagStr != "" {
				cflags = append(cflags, fmt.Sprintf("'%s'", flagStr))
			}
		}
		if after, ok := strings.CutPrefix(env, "CXXFLAGS="); ok {
			flagStr := after
			flagStr = m.expandVariables(flagStr)
			if flagStr != "" {
				cxxflags = append(cxxflags, fmt.Sprintf("'%s'", flagStr))
			}
		}
	}

	// Append "include_dirs" and "lib_dirs"  from port.toml to cross-file args.
	// because meson ignores the CFLAGS/CXXFLAGS/LDFLAGS env var during cross-compilation.
	for _, includeDir := range m.IncludeDirs {
		includeDir = m.ExprVars.Expand(includeDir)
		m.appendIncludeArgs(&includeArgs, includeDir)
	}
	for _, libDir := range m.LibDirs {
		libDir = m.ExprVars.Expand(libDir)
		m.appendLinkArgs(&linkArgs, libDir)
	}

	// Append CFLAGS to c_args, CXXFLAGS to cpp_args.
	// CFLAGS/CXXFLAGS should come FIRST to have higher priority in compiler include search order
	cflags = append(cflags, includeArgs...)
	cxxflags = append(cxxflags, includeArgs...)

	// Use [built-in options] section for Meson 0.56+ (recommended way).
	fmt.Fprintf(&buffers, "\n[built-in options]\n")
	fmt.Fprintf(&buffers, "c_args = [%s]\n", strings.Join(cflags, ",\n  "))
	fmt.Fprintf(&buffers, "cpp_args = [%s]\n", strings.Join(cxxflags, ",\n  "))

	fmt.Fprintf(&buffers, "c_link_args = [%s]\n", strings.Join(linkArgs, ",\n  "))
	fmt.Fprintf(&buffers, "cpp_link_args = [%s]\n", strings.Join(linkArgs, ",\n  "))
	crossFilePath := filepath.Join(m.PortConfig.BuildDir, "cross_file.toml")
	if err := os.WriteFile(crossFilePath, buffers.Bytes(), os.ModePerm); err != nil {
		return "", err
	}

	return crossFilePath, nil
}

func (m meson) generateNativeFile() (string, error) {
	var buffers bytes.Buffer

	// dev_dependencies' .pc files use absolute paths (not sysroot-relative).
	devTargetDir := filepath.Join(m.PortConfig.StagingDir, m.PortConfig.HostName+"-dev")
	devPkgConfigPaths := []string{
		filepath.Join(devTargetDir, "lib", "pkgconfig"),
		filepath.Join(devTargetDir, "share", "pkgconfig"),
	}

	fmt.Fprintf(&buffers, "[binaries]\n")

	// Create a wrapper script for pkg-config that includes dev dependencies in PKG_CONFIG_PATH
	// This wrapper ensures that pkg-config can find build-time dependencies
	// For native build, we need to search system paths for system libraries like glib-2.0
	wrapperPath := filepath.Join(m.PortConfig.BuildDir, "pkg-config.sh")

	// Get system pkg-config search paths (default paths for x86_64-linux)
	systemPkgConfigPath := strings.Join([]string{
		"/usr/lib/x86_64-linux-gnu/pkgconfig",
		"/usr/lib/pkgconfig",
		"/usr/share/pkgconfig",
	}, ":")

	// Prepend dev dependencies paths before system paths so dev dependencies are found first
	// This ensures that celer-installed tools (like wayland-scanner) take priority over system versions
	mergedPaths := append(devPkgConfigPaths, systemPkgConfigPath)

	// pkg-config wrapper that includes dev dependencies' pkg-config paths.
	// This wrapper is used by meson to find build-time dependencies.
	// For native build, we need to search system paths for system libraries.
	pkgconfPath := filepath.Join(devTargetDir, "bin", "pkgconf")
	if fileio.PathExists(pkgconfPath) {
		wrapperContent := fmt.Sprintf(`#!/bin/bash
	export PKG_CONFIG_PATH="%s"
	unset PKG_CONFIG_SYSROOT_DIR
	unset PKG_CONFIG_LIBDIR
	exec %s "$@"
	`, strings.Join(mergedPaths, ":"), pkgconfPath)

		if err := os.WriteFile(wrapperPath, []byte(wrapperContent), 0755); err != nil {
			return "", fmt.Errorf("failed to create pkg-config wrapper -> %w", err)
		}

		// Use the wrapper script as the pkg-config binary
		fmt.Fprintf(&buffers, "pkgconfig = '%s'\n", filepath.ToSlash(wrapperPath))
		fmt.Fprintf(&buffers, "pkg-config = '%s'\n", filepath.ToSlash(wrapperPath))
	}

	pythonPath, err := m.pythonPath()
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&buffers, "python = '%s'\n", filepath.ToSlash(pythonPath))

	fmt.Fprintf(&buffers, "\n[properties]\n")
	buffers.WriteString("cross_file = 'false'\n")

	var (
		cArgs    []string
		cppArgs  []string
		linkArgs []string
	)

	// Add dev dependencies' include directory to native file's built-in options.
	// This is needed for build-time tools (e.g., wayland-scanner) that need to find headers from dev dependencies.
	// Meson should use pkg-config for dependencies, but we explicitly add the include path for build-time tools.
	devIncludeDir := filepath.Join(devTargetDir, "include")

	if fileio.PathExists(devIncludeDir) {
		m.appendIncludeArgs(&cArgs, devIncludeDir)
		m.appendIncludeArgs(&cppArgs, devIncludeDir)
	}

	// Append "include_dirs" and "lib_dirs"  from port.toml to cross-file args.
	// because meson ignores the CFLAGS/CXXFLAGS/LDFLAGS env var during cross-compilation.
	for _, includeDir := range m.IncludeDirs {
		includeDir = m.ExprVars.Expand(includeDir)
		m.appendIncludeArgs(&cArgs, includeDir)
		m.appendIncludeArgs(&cppArgs, includeDir)
	}
	for _, libDir := range m.LibDirs {
		libDir = m.ExprVars.Expand(libDir)
		m.appendLinkArgs(&linkArgs, libDir)
	}

	devLibDir := filepath.Join(devTargetDir, "lib")
	devLib64Dir := filepath.Join(devTargetDir, "lib64")
	if fileio.PathExists(devLibDir) {
		m.appendLinkArgs(&linkArgs, devLibDir)
	}
	if fileio.PathExists(devLib64Dir) {
		m.appendLinkArgs(&linkArgs, devLib64Dir)
	}

	// Add rpath to allow the bin to locate the libraries in the relative lib dir.
	// This ensures compiled binaries can run directly without configuring LD_LIBRARY_PATH.
	// For native build, we typically use gcc or clang on Linux.
	// $ORIGIN/../.. resolves to <prefix>/lib for extension modules under
	// lib/pythonX/site-packages, so they can find the libraries installed there.
	switch runtime.GOOS {
	case "linux":
		linkArgs = append(linkArgs, "'-Wl,-rpath=$ORIGIN/../lib'")
		linkArgs = append(linkArgs, "'-Wl,-rpath=$ORIGIN/../lib64'")
		linkArgs = append(linkArgs, "'-Wl,-rpath=$ORIGIN/../..'")
	case "darwin":
		// TODO: it may support in the future for darwin.
	}

	// Write [built-in options] section if we have any options.
	if len(cArgs) > 0 || len(cppArgs) > 0 || len(linkArgs) > 0 {
		fmt.Fprintf(&buffers, "\n[built-in options]\n")
		if len(cArgs) > 0 {
			fmt.Fprintf(&buffers, "c_args = [%s]\n", strings.Join(cArgs, ",\n  "))
		}
		if len(cppArgs) > 0 {
			fmt.Fprintf(&buffers, "cpp_args = [%s]\n", strings.Join(cppArgs, ",\n  "))
		}

		if len(linkArgs) > 0 {
			fmt.Fprintf(&buffers, "c_link_args = [%s]\n", strings.Join(linkArgs, ",\n  "))
			fmt.Fprintf(&buffers, "cpp_link_args = [%s]\n", strings.Join(linkArgs, ",\n  "))
		}
	}

	nativeFilePath := filepath.Join(m.PortConfig.BuildDir, "native_file.toml")
	if err := os.WriteFile(nativeFilePath, buffers.Bytes(), os.ModePerm); err != nil {
		return "", err
	}

	return nativeFilePath, nil
}

func (m meson) appendIncludeArgs(includeArgs *[]string, includeDir string) {
	toolchain := m.Ctx.Platform().GetToolchain()
	includeDir = filepath.ToSlash(includeDir)

	switch toolchain.GetName() {
	case "gcc", "clang":
		*includeArgs = append(*includeArgs, fmt.Sprintf("'-isystem%s'", includeDir))

	case "msvc", "clang-cl":
		*includeArgs = append(*includeArgs, fmt.Sprintf("'/I %q'", includeDir))

	default:
		panic(fmt.Sprintf("unexpected cross tool: %s", toolchain.GetName()))
	}
}

func (m meson) appendSystemIncludeArgs(includeArgs *[]string, includeDir string) {
	toolchain := m.Ctx.Platform().GetToolchain()
	includeDir = filepath.ToSlash(includeDir)

	switch toolchain.GetName() {
	case "gcc", "clang":
		*includeArgs = append(*includeArgs, fmt.Sprintf("'-idirafter%s'", includeDir))

	default:
		// MSVC/clang-cl have no -idirafter equivalent.
		m.appendIncludeArgs(includeArgs, includeDir)
	}
}

func (m meson) appendLinkArgs(linkArgs *[]string, linkDir string) {
	toolchain := m.Ctx.Platform().GetToolchain()
	linkDir = filepath.ToSlash(linkDir)
	toolchainName := toolchain.GetName()

	switch runtime.GOOS {
	case "linux":
		if toolchainName == "gcc" || toolchainName == "clang" {
			*linkArgs = append(*linkArgs, fmt.Sprintf("'-L%s'", linkDir))
			*linkArgs = append(*linkArgs, fmt.Sprintf(`'-Wl,-rpath-link,%s'`, linkDir))
		}

	case "windows":
		if toolchainName == "msvc" || toolchainName == "clang-cl" {
			*linkArgs = append(*linkArgs, fmt.Sprintf("'/LIBPATH:\"%s\"'", linkDir))
		}

	case "darwin":
		// TODO: it may supported in the future for darwin.
	}
}

func (m meson) pythonPath() (string, error) {
	tmpDevPython := filepath.Join(m.PortConfig.StagingDir, m.PortConfig.HostName+"-dev", "bin", "python3")
	if fileio.PathExists(tmpDevPython) {
		return tmpDevPython, nil
	}

	if buildtools.PythonTool == nil || buildtools.PythonTool.Path == "" {
		return "", fmt.Errorf("python3 should be set up in advance")
	}

	return buildtools.PythonTool.Path, nil
}
