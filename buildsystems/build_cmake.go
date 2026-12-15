package buildsystems

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/internal/cmd"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/logger"
)

const (
	visualStudio_18_2026 = "Visual Studio 18 2026"
	visualStudio_17_2022 = "Visual Studio 17 2022"
	visualStudio_16_2019 = "Visual Studio 16 2019"
	visualStudio_15_2017 = "Visual Studio 15 2017 Win64"
	visualStudio_14_2015 = "Visual Studio 14 2015 Win64"
)

func NewCMake(config *BuildConfig) *cmake {
	return &cmake{
		BuildConfig: config,
		buildSystem: config.BuildSystem,
	}
}

type cmake struct {
	*BuildConfig
	buildSystem string
}

func (c cmake) Name() string {
	return "cmake"
}

func (c cmake) CheckTools() []string {
	tools := c.defaultBuildTools()

	// Add build tools dynamically.
	toolchainName := c.Ctx.Platform().GetToolchain().GetName()
	if toolchainName == "clang" || c.CMakeGenerator == "Ninja" {
		tools = append(tools, "ninja")
	}

	// In windows, the default toolchain is Visual Studio,
	// so vswhere is required to find installed Visual Studio.
	if runtime.GOOS == "windows" && c.CMakeGenerator == "" {
		tools = append(tools, "vswhere")
	}

	return tools
}

func (c *cmake) preConfigure() error {
	toolchain := c.Ctx.Platform().GetToolchain()

	// For MSVC build with Ninja generator, we need to set INCLUDE and LIB env vars.
	// Visual Studio generator handles these automatically via MSBuild.
	// Ninja generator requires explicit environment variables for RC.exe and link.exe to find system headers/libs.
	// Note: Environment variables set in toolchain_file.cmake only affect CMake's configure phase,
	// not the build phase when Ninja invokes RC.exe and link.exe.
	if runtime.GOOS == "windows" && c.CMakeGenerator == "Ninja" {
		if toolchain.GetName() == "msvc" || toolchain.GetName() == "clang-cl" {
			msvcEnvs, err := toolchains.ReadMSVCEnvs(toolchain)
			if err != nil {
				return err
			}

			c.envBackup.setenv("INCLUDE", msvcEnvs["INCLUDE"])
			c.envBackup.setenv("LIB", msvcEnvs["LIB"])
		}
	}

	return c.BuildConfig.preConfigure()
}

func (c cmake) configureOptions() ([]string, error) {
	var (
		toolchain = c.Ctx.Platform().GetToolchain()
		rootfs    = c.Ctx.Platform().GetRootFS()
		options   = slices.Clone(c.Options)
	)

	// When use clang-cl with visual studio, we must to set toolset by "-T".
	if runtime.GOOS == "windows" && strings.HasPrefix(c.CMakeGenerator, "Visual Studio") {
		switch toolchain.GetName() {
		case "clang-cl":
			options = append(options, "-T ClangCL")
		case "clang":
			return nil, fmt.Errorf("visual studio's clang is not supported with visual studio generator")
		}
	}

	if !c.BuildConfig.DevDep {
		options = append(options, fmt.Sprintf("-DCMAKE_TOOLCHAIN_FILE=%s/toolchain_file.cmake", dirs.WorkspaceDir))
	} else {
		options = append(options, `-DCMAKE_INSTALL_RPATH=$ORIGIN/../lib;$ORIGIN/../lib64`)
	}

	// Set CMAKE_INSTALL_PREFIX.
	options = append(options, "-DCMAKE_INSTALL_PREFIX="+c.PortConfig.PackageDir)

	// Set CMAKE_BUILD_TYPE.
	if c.multiConfigGenerator() {
		// CMAKE_BUILD_TYPE is not supported in multi-config generator.
		options = slices.DeleteFunc(options, func(element string) bool {
			return strings.HasPrefix(element, "-DCMAKE_BUILD_TYPE=")
		})
		if !hasCMakeConfigurationTypes(options) {
			options = append(options, "-DCMAKE_CONFIGURATION_TYPES=Debug;Release;RelWithDebInfo;MinSizeRel")
		}
	} else {
		// Append `CMAKE_BUILD_TYPE` if not contains it.
		hasCMakeBuildType := slices.ContainsFunc(options, func(opt string) bool {
			return strings.HasPrefix(opt, "-DCMAKE_BUILD_TYPE=")
		})
		if !hasCMakeBuildType {
			if c.DevDep {
				options = append(options, "-DCMAKE_BUILD_TYPE=Release")
			} else {
				options = append(options, "-DCMAKE_BUILD_TYPE="+c.formatBuildType())
			}
		}
	}

	// Set build library type(remove user defined first).
	options = slices.DeleteFunc(options, func(element string) bool {
		return strings.HasPrefix(element, "-DBUILD_SHARED_LIBS=") ||
			strings.HasPrefix(element, "-DBUILD_STATIC_LIBS=")
	})
	intent := c.BuildConfig.buildLibraryType()
	if intent.shared && intent.static {
		options = append(options, "-DBUILD_SHARED_LIBS=ON")
		options = append(options, "-DBUILD_STATIC_LIBS=ON")
	}
	if intent.shared {
		options = append(options, "-DBUILD_SHARED_LIBS=ON")
	} else {
		options = append(options, "-DBUILD_SHARED_LIBS=OFF")
	}

	// Set C standard.
	if c.CStandard != "" {
		options = append(options, "-DCMAKE_C_STANDARD="+strings.TrimPrefix(c.CStandard, "c"))
		options = append(options, "-DCMAKE_C_STANDARD_REQUIRED=ON")
	}

	// Set C++ standard.
	if c.CXXStandard != "" {
		options = append(options, "-DCMAKE_CXX_STANDARD="+strings.TrimPrefix(c.CXXStandard, "c++"))
		options = append(options, "-DCMAKE_CXX_STANDARD_REQUIRED=ON")
	}

	// Append "include_dirs" from port.toml to CMAKE_C_FLAGS_INIT and CMAKE_CXX_FLAGS_INIT
	// because cmake may ignores the CFLAGS/CXXFLAGS/LDFLAGS env var during cross-compilation.
	for _, includeDir := range c.IncludeDirs {
		includeDir = c.ExprVars.Expand(includeDir)
		options = append(options, fmt.Sprintf("-DCMAKE_C_FLAGS_INIT=%s", includeDir))
		options = append(options, fmt.Sprintf("-DCMAKE_CXX_FLAGS_INIT=%s", includeDir))
	}
	for _, libDir := range c.LibDirs {
		libDir = c.ExprVars.Expand(libDir)
		options = append(options, fmt.Sprintf("-DCMAKE_SHARED_LINKER_FLAGS_INIT=%s", libDir))
		options = append(options, fmt.Sprintf("-DCMAKE_MODULE_LINKER_FLAGS_INIT=%s", libDir))
		options = append(options, fmt.Sprintf("-DCMAKE_EXE_LINKER_FLAGS_INIT=%s", libDir))
	}

	// Override `CMAKE_FIND_ROOT_PATH` defined in toolchain file.
	// For DevDep or HostDev (host tools), don't include rootfs to avoid finding target arch binaries.
	targetDir := filepath.Join(c.PortConfig.StagingDir, c.PortConfig.LibraryDir)
	rootPaths := []string{filepath.ToSlash(targetDir)}
	if rootfs != nil && !c.BuildConfig.DevDep && !c.BuildConfig.HostDev {
		rootPaths = append(rootPaths, rootfs.GetAbsDir())
	}
	tmpTargetDir := filepath.Join(c.PortConfig.StagingDir, c.PortConfig.HostName+"-dev")
	options = append(options, "-DCMAKE_FIND_ROOT_PATH="+strings.Join(rootPaths, ";"))
	options = append(options, "-DSTAGING_DIR="+filepath.ToSlash(targetDir))
	options = append(options, "-DDEV_STAGING_DIR="+filepath.ToSlash(tmpTargetDir))

	// Enable verbose makefile.
	if c.Ctx.Verbose() {
		options = append(options, "-DCMAKE_VERBOSE_MAKEFILE=ON")
	}

	// Set minimum CMake policy version to support in old CMakeLists.txt (default is 3.5).
	minmumVersion := c.Ctx.Platform().GetToolchain().GetCMakePolicyVersionMinimum()
	if strings.TrimSpace(minmumVersion) == "" {
		options = append(options, "-DCMAKE_POLICY_VERSION_MINIMUM=3.5")
	} else {
		options = append(options, "-DCMAKE_POLICY_VERSION_MINIMUM="+strings.TrimSpace(minmumVersion))
	}

	// Replace placeholders.
	for index, value := range options {
		options[index] = c.expandVariables(value)
	}

	// Convert Windows paths to forward slashes in CMake options to avoid escape sequence issues.
	// This is especially important for paths passed via -D options like -DVAR=path or -DVAR="path".
	if runtime.GOOS == "windows" {
		for index, value := range options {
			if strings.HasPrefix(value, "-D") {
				parts := strings.SplitN(value, "=", 2)
				if len(parts) == 2 {
					parts[1] = filepath.ToSlash(parts[1])
					options[index] = strings.Join(parts, "=")
				}
			}
		}
	}

	return options, nil
}

func (c cmake) configured() bool {
	// Resolve the generator first: the build and install steps need it to pass the right
	// --config for a multi-config generator (Visual Studio, Xcode).
	if err := c.detectGenerator(); err != nil {
		logger.Printf(logger.Error, "failed to detect generator -> %s", err)
		return false
	}

	// Staged deps live in a temp dir for each build. This dir is deleted after install.
	// So if the port has deps, any leftover CMakeCache.txt will always point to a deleted dir.
	if len(c.Dependencies) > 0 || len(c.DevDependencies) > 0 {
		return false
	}

	cmakeCache := filepath.Join(c.PortConfig.BuildDir, "CMakeCache.txt")
	if !fileio.PathExists(c.PortConfig.RepoDir) || !fileio.PathExists(cmakeCache) {
		return false
	}

	var buildFiles []string
	switch {
	case c.CMakeGenerator == "Ninja":
		buildFiles = []string{
			filepath.Join(c.PortConfig.BuildDir, "build.ninja"),
			filepath.Join(c.PortConfig.BuildDir, "rules.ninja"),
		}
	case c.CMakeGenerator == "Unix Makefiles":
		buildFiles = []string{filepath.Join(c.PortConfig.BuildDir, "Makefile")}
	case strings.HasPrefix(c.CMakeGenerator, "Visual Studio"):
		buildFiles = []string{
			filepath.Join(c.PortConfig.BuildDir, c.PortConfig.LibName+".sln"),
			filepath.Join(c.PortConfig.BuildDir, c.PortConfig.LibName+".vcxproj"),
		}
	default:
		return false
	}

	for _, buildFile := range buildFiles {
		if !fileio.PathExists(buildFile) {
			return false
		}
	}

	return true
}

func (c cmake) Configure(options []string) error {
	toolchain := c.Ctx.Platform().GetToolchain()
	rootfs := c.Ctx.Platform().GetRootFS()

	// Host-side dev dependencies must not inherit the target toolchain's
	// CC/CXX/AR/... from previously built cross packages. Otherwise CMake
	// may lock onto a target compiler (for example aarch64-linux-gnu-g++) and
	// produce an un-runnable host tool inside x86_64-linux-dev.
	systemName := c.Name()
	if c.ApplyEnvs {
		systemName = systemName + "_apply_envs"
	}
	if (c.DevDep || c.HostDev) && toolchain.GetName() != "msvc" && toolchain.GetName() != "clang-cl" {
		toolchain.ClearEnvs()
	} else {
		toolchain.SetEnvs(rootfs, systemName, c.Envs)
	}

	// Remove build dir and create it for configure.
	if err := os.RemoveAll(c.PortConfig.BuildDir); err != nil {
		return err
	}

	// Create build dir if not exists.
	if err := os.MkdirAll(c.PortConfig.BuildDir, os.ModePerm); err != nil {
		return err
	}

	// Assemble args into a single command string.
	var args []string
	if c.CMakeGenerator == "" {
		args = append(args, "-S", c.PortConfig.SrcDir)
		args = append(args, "-B", c.PortConfig.BuildDir)
	} else {
		args = append(args, "-G", c.CMakeGenerator)
		args = append(args, "-S", c.PortConfig.SrcDir)
		args = append(args, "-B", c.PortConfig.BuildDir)
	}
	args = append(args, options...)

	// Execute configure.
	title := fmt.Sprintf("[configure %s]", c.PortConfig.nameVersion())
	executor := c.newExecutor(title, "cmake", args...)
	executor.SetWorkDir(c.PortConfig.BuildDir)
	executor.SetLogPath(c.GetLogPath("configure"))
	if err := executor.Execute(); err != nil {
		return err
	}

	return nil
}

func (c cmake) buildOptions() ([]string, error) {
	// CMAKE_BUILD_TYPE is useless for MSVC, use --config Debug/Relase instead.
	var options []string
	if c.multiConfigGenerator() {
		options = append(options, "--config", c.formatBuildType())
	}

	return options, nil
}

func (c cmake) Build(options []string) error {
	// Assemble args.
	var args []string
	args = append(args, "--build", c.PortConfig.BuildDir)
	args = append(args, options...)
	args = append(args, "--parallel", strconv.Itoa(c.PortConfig.Jobs))

	// Execute build.
	title := fmt.Sprintf("[build %s@%s]", c.PortConfig.LibName, c.PortConfig.LibVersion)
	executor := c.newExecutor(title, "cmake", args...)
	executor.SetWorkDir(c.PortConfig.BuildDir)
	executor.SetLogPath(c.GetLogPath("build"))
	if err := executor.Execute(); err != nil {
		return err
	}

	return nil
}

func (c cmake) installOptions() ([]string, error) {
	// CMAKE_BUILD_TYPE is useless for MSVC, use --config Debug/Relase instead.
	var options []string
	if c.multiConfigGenerator() {
		options = append(options, "--config", c.formatBuildType())
	}

	return options, nil
}

func (c cmake) Install(options []string) error {
	// Assemble args.
	var args []string
	args = append(args, "--install", c.PortConfig.BuildDir)
	args = append(args, options...)

	// Execute install.
	title := fmt.Sprintf("[install %s@%s]", c.PortConfig.LibName, c.PortConfig.LibVersion)
	executor := c.newExecutor(title, "cmake", args...)
	executor.SetWorkDir(c.PortConfig.BuildDir)
	executor.SetLogPath(c.GetLogPath("install"))

	// Some projects run CMake again from their install script (for example to
	// verify the generated package config, e.g. adios2).
	// That sub-project does not use our toolchain file, so export the target
	// compilers or it falls back to host tools (and fails when linking with the sysroot).
	if rootfs := c.Ctx.Platform().GetRootFS(); rootfs != nil {
		toolchain := c.Ctx.Platform().GetToolchain()
		sysroot := rootfs.GetAbsDir()
		executor.SetEnv("CC", toolchain.GetCC()+" --sysroot="+sysroot)
		executor.SetEnv("CXX", toolchain.GetCXX()+" --sysroot="+sysroot)
		if fc := toolchain.GetFC(); fc != "" {
			executor.SetEnv("FC", fc+" --sysroot="+sysroot)
		}
	}
	if err := executor.Execute(); err != nil {
		return err
	}

	return nil
}

func (c cmake) formatBuildType() string {
	switch c.BuildType {
	case "release":
		return "Release"

	case "debug":
		return "Debug"

	case "relwithdebinfo":
		return "RelWithDebInfo"

	case "minsizerel":
		return "MinSizeRel"

	default:
		return "Release"
	}
}

func (c *cmake) detectGenerator() error {
	if c.CMakeGenerator == "" {
		switch runtime.GOOS {
		case "darwin":
			c.CMakeGenerator = "Xcode"
		case "linux":
			c.CMakeGenerator = "Unix Makefiles"
		case "windows":
			if c.Ctx.Platform().GetToolchain().GetName() == "clang" {
				c.CMakeGenerator = "Ninja"
			} else {
				msvcGenerator, err := detectMSVCGenerator()
				if err != nil {
					return err
				}
				c.CMakeGenerator = msvcGenerator
			}
		}
	} else if !c.generatorSupported() {
		return fmt.Errorf("unsupported cmake generator: %q", c.CMakeGenerator)
	}

	return nil
}

func (c cmake) generatorSupported() bool {
	switch c.CMakeGenerator {
	case "Ninja", "Unix Makefiles":
		return true
	}

	return c.multiConfigGenerator()
}

func (c cmake) multiConfigGenerator() bool {
	switch {
	case strings.HasPrefix(c.CMakeGenerator, "Visual Studio"):
		return true
	case c.CMakeGenerator == "Xcode":
		return true
	case c.CMakeGenerator == "Ninja Multi-Config":
		return true
	default:
		return false
	}
}

func detectMSVCGenerator() (string, error) {
	// Query all available msvc installation paths.
	args := []string{
		"-products", "*",
		"-requires", "Microsoft.VisualStudio.Component.VC.Tools.x86.x64",
		"-property", "installationPath",
	}
	exector := cmd.NewExecutor("[detect msvc generator]", "vswhere", args...)
	output, err := exector.ExecuteOutput()
	if err != nil {
		return "", err
	}

	// Trim the output.
	msvcDir := strings.TrimSpace(output)
	if msvcDir == "" {
		return "", fmt.Errorf("msvc not found, please install msvc first")
	}

	// return msvc name.
	switch {
	case strings.Contains(msvcDir, "18"):
		return visualStudio_18_2026, nil
	case strings.Contains(msvcDir, "2022"):
		return visualStudio_17_2022, nil
	case strings.Contains(msvcDir, "2019"):
		return visualStudio_16_2019, nil
	case strings.Contains(msvcDir, "2017"):
		return visualStudio_15_2017, nil
	case strings.Contains(msvcDir, "2015"):
		return visualStudio_14_2015, nil
	default:
		return "", fmt.Errorf("unsupported visual studio version: %s", msvcDir)
	}
}

func hasCMakeConfigurationTypes(values []string) bool {
	return slices.ContainsFunc(values, func(value string) bool {
		key, _, _ := strings.Cut(strings.TrimSpace(value), "=")
		return strings.TrimPrefix(key, "-D") == "CMAKE_CONFIGURATION_TYPES"
	})
}
