package buildsystems

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/context"
	pkgcmake "github.com/celer-pkg/celer/internal/cmake"
	"github.com/celer-pkg/celer/internal/cmd"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/logger"
	"github.com/celer-pkg/celer/internal/pc"
	"github.com/celer-pkg/celer/internal/refs"
	"github.com/celer-pkg/celer/internal/ros"
	"github.com/celer-pkg/celer/internal/script"
	"github.com/celer-pkg/celer/pkgcache"
)

var (
	CStandards   = []string{"c90", "c99", "c11", "c17", "c23"}
	CXXStandards = []string{"c++98", "c++11", "c++14", "c++17", "c++20", "c++23"}
	buildSystems = []string{"cmake", "makefiles", "meson", "qmake", "b2", "gyp", "bazel", "nobuild", "prebuilt", "pip", "custom"}
)

type PortConfig struct {
	LibName         string   // like: `ffmpeg`
	LibVersion      string   // like: `4.4`
	Archive         string   // like: `ffmpeg-4.4.tar.xz`
	Url             string   // like: `https://ffmpeg.org/releases/ffmpeg-4.4.tar.xz`
	Checksum        string   // Checksum(sha-256) of the archive, used for verification and caching.
	IgnoreSubmodule bool     // whether ignore submodule during git clone.
	IgnoreLFS       bool     // whether skip Git LFS download during git clone.
	HostName        string   // like: `x86_64-linux`, `x86_64-windows`
	ProjectName     string   // toml filename in conf/projects.
	SrcDir          string   // for example: ${workspace}/buildtrees/icu@75.1/src/icu4c/source
	RepoDir         string   // for example: ${workspace}/buildtrees/icu@75.1/src
	BuildDir        string   // for example: ${workspace}/buildtrees/ffmpeg/x86_64-linux-20.04-release
	PackageDir      string   // for example: ${workspace}/packages/x86_64-linux-20.04/project_01/release/ffmpeg-3.4.13
	LibraryDir      string   // for example: aarch64-linux-gnu-gcc-9.2/project_01_standard/release
	IncludeDirs     []string // headers not in standard include path.
	LibDirs         []string // libs not in standard lib path.
	Jobs            int      // number of jobs to run in parallel
	DevDep          bool     // whether dev dependency
	HostDev         bool     // whether native build
	PortFile        string   // the file path of port.toml
	StagingDir      string   // per-port staging dir under tmp

	Ctx context.Context `toml:"-"`
}

func (p PortConfig) nameVersion() string {
	if p.DevDep || p.HostDev {
		return fmt.Sprintf("%s@%s-dev", p.LibName, p.LibVersion)
	} else {
		return fmt.Sprintf("%s@%s", p.LibName, p.LibVersion)
	}
}

type buildSystem interface {
	eventHook

	Name() string
	CheckTools() []string
	GetLogPath(suffix string) string

	// Clean repo.
	Clean() error

	// Clone & patch source code
	Clone(repoUrl, repoRef, archiveName string, depth int) error
	ApplyPatches() error
	UpdateSubmodules() error

	// Configure
	configureOptions() ([]string, error)
	configured() bool
	Configure(options []string) error

	// Build
	buildOptions() ([]string, error)
	Build(options []string) error

	// Install
	installOptions() ([]string, error)
	Install(options []string) error

	setupEnvs()
	rollbackEnvs()

	expandOptions()
}

type libraryType struct {
	shared bool
	static bool
}

type BuildConfig struct {
	Url              string   `toml:"url,omitempty"`      // Used to override url in package.
	Checksum         string   `toml:"checksum,omitempty"` // Used to override checksum in package.
	SystemName       string   `toml:"system_name,omitempty"`
	SystemNames      []string `toml:"system_names,omitempty"`
	SystemNameExcept string   `toml:"system_name_except,omitempty"`
	SystemProcessor  string   `toml:"system_processor,omitempty"`
	ToolchainName    string   `toml:"toolchain_name,omitempty"`
	ToolchainVersion string   `toml:"toolchain_version,omitempty"`

	// Build System
	BuildSystem         string `toml:"build_system"`
	BuildSystem_Windows string `toml:"build_system_windows,omitempty"`
	BuildSystem_Linux   string `toml:"build_system_linux,omitempty"`
	BuildSystem_Darwin  string `toml:"build_system_darwin,omitempty"`

	// CMakeGenerator
	CMakeGenerator         string `toml:"cmake_generator,omitempty"`
	CMakeGenerator_Windows string `toml:"cmake_generator_windows,omitempty"`
	CMakeGenerator_Linux   string `toml:"cmake_generator_linux,omitempty"`
	CMakeGenerator_Darwin  string `toml:"cmake_generator_darwin,omitempty"`

	// Build Tools
	BuildTools         []string `toml:"build_tools,omitempty"`
	BuildTools_Windows []string `toml:"build_tools_windows,omitempty"`
	BuildTools_Linux   []string `toml:"build_tools_linux,omitempty"`
	BuildTools_Darwin  []string `toml:"build_tools_darwin,omitempty"`

	// Python packages installed by build_system = "pip".
	PythonPackages []string `toml:"python_packages,omitempty"`

	// Library type configure field is not mandatory.
	BuildShared         *bool `toml:"build_shared,omitempty"`
	BuildShared_Windows *bool `toml:"build_shared_windows,omitempty"`
	BuildShared_Linux   *bool `toml:"build_shared_linux,omitempty"`
	BuildShared_Darwin  *bool `toml:"build_shared_darwin,omitempty"`

	// BuildStatic
	BuildStatic         *bool `toml:"build_static,omitempty"`
	BuildStatic_Windows *bool `toml:"build_static_windows,omitempty"`
	BuildStatic_Linux   *bool `toml:"build_static_linux,omitempty"`
	BuildStatic_Darwin  *bool `toml:"build_static_darwin,omitempty"`

	// Makefiles-only: for makefiles project, build shared/static may have different options.
	// Empty defaults to --enable-shared / --enable-static for backward compatibility.
	BuildSharedOption string `toml:"build_shared_option,omitempty"`
	BuildStaticOption string `toml:"build_static_option,omitempty"`

	// C Standard
	CStandard         string `toml:"c_standard,omitempty"`
	CStandard_Windows string `toml:"c_standard_windows,omitempty"`
	CStandard_Linux   string `toml:"c_standard_linux,omitempty"`
	CStandard_Darwin  string `toml:"c_standard_darwin,omitempty"`

	// C++ Standard
	CXXStandard         string `toml:"cxx_standard,omitempty"`
	CXXStandard_Windows string `toml:"cxx_standard_windows,omitempty"`
	CXXStandard_Linux   string `toml:"cxx_standard_linux,omitempty"`
	CXXStandard_Darwin  string `toml:"cxx_standard_darwin,omitempty"`

	// Build Type
	BuildType         string `toml:"build_type,omitempty"`
	BuildType_Windows string `toml:"build_type_windows,omitempty"`
	BuildType_Linux   string `toml:"build_type_linux,omitempty"`
	BuildType_Darwin  string `toml:"build_type_darwin,omitempty"`

	// Environment Variables
	Envs         []string `toml:"envs,omitempty"`
	Envs_Windows []string `toml:"envs_windows,omitempty"`
	Envs_Linux   []string `toml:"envs_linux,omitempty"`
	Envs_Darwin  []string `toml:"envs_darwin,omitempty"`

	// Pathces
	Patches         []string `toml:"patches,omitempty"`
	Patches_Windows []string `toml:"patches_windows,omitempty"`
	Patches_Linux   []string `toml:"patches_linux,omitempty"`
	Patches_Darwin  []string `toml:"patches_darwin,omitempty"`

	// BuildInSource
	// Here use *bool is distinguish `not configured`` and `configured false``
	BuildInSource         bool  `toml:"build_in_source,omitempty"`
	BuildInSource_Windows *bool `toml:"build_in_source_windows,omitempty"`
	BuildInSource_Linux   *bool `toml:"build_in_source_linux,omitempty"`
	BuildInSource_Darwin  *bool `toml:"build_in_source_darwin,omitempty"`

	// ApplyEnvs applies the toolchain CC/CXX/AR/... envs to CMake builds and
	// exports the Python env. Useful for Rust/Cargo cross-compilation that
	// needs CC/CXX env vars.
	ApplyEnvs bool `toml:"apply_envs,omitempty"`

	// Autogen Options
	AutogenOptions         []string `toml:"autogen_options,omitempty"`
	AutogenOptions_Windows []string `toml:"autogen_options_windows,omitempty"`
	AutogenOptions_Linux   []string `toml:"autogen_options_linux,omitempty"`
	AutogenOptions_Darwin  []string `toml:"autogen_options_darwin,omitempty"`

	// Dependencies
	Dependencies         []string `toml:"dependencies,omitempty"`
	Dependencies_Windows []string `toml:"dependencies_windows,omitempty"`
	Dependencies_Linux   []string `toml:"dependencies_linux,omitempty"`
	Dependencies_Darwin  []string `toml:"dependencies_darwin,omitempty"`

	// Dev Dependencies
	DevDependencies         []string `toml:"dev_dependencies,omitempty"`
	DevDependencies_Windows []string `toml:"dev_dependencies_windows,omitempty"`
	DevDependencies_Linux   []string `toml:"dev_dependencies_linux,omitempty"`
	DevDependencies_Darwin  []string `toml:"dev_dependencies_darwin,omitempty"`

	// Event hooks for PreConfigure
	PreConfigure         []string `toml:"pre_configure,omitempty"`
	PreConfigure_Windows []string `toml:"pre_configure_windows,omitempty"`
	PreConfigure_Linux   []string `toml:"pre_configure_linux,omitempty"`
	PreConfigure_Darwin  []string `toml:"pre_configure_darwin,omitempty"`

	// Event hooks for Configure
	CustomConfigure         []string `toml:"configure,omitempty"`
	CustomConfigure_Windows []string `toml:"configure_windows,omitempty"`
	CustomConfigure_Linux   []string `toml:"configure_linux,omitempty"`
	CustomConfigure_Darwin  []string `toml:"configure_darwin,omitempty"`

	// Event hooks for PostConfigure
	PostConfigure         []string `toml:"post_configure,omitempty"`
	PostConfigure_Windows []string `toml:"post_configure_windows,omitempty"`
	PostConfigure_Linux   []string `toml:"post_configure_linux,omitempty"`
	PostConfigure_Darwin  []string `toml:"post_configure_darwin,omitempty"`

	// Event hooks for PreBuild
	PreBuild         []string `toml:"pre_build,omitempty"`
	PreBuild_Windows []string `toml:"pre_build_windows,omitempty"`
	PreBuild_Linux   []string `toml:"pre_build_linux,omitempty"`
	PreBuild_Darwin  []string `toml:"pre_build_darwin,omitempty"`

	// Event hooks for Build
	CustomBuild         []string `toml:"build,omitempty"`
	CustomBuild_Windows []string `toml:"build_windows,omitempty"`
	CustomBuild_Linux   []string `toml:"build_linux,omitempty"`
	CustomBuild_Darwin  []string `toml:"build_darwin,omitempty"`

	// Event hooks for PostBuild
	PostBuild         []string `toml:"post_build,omitempty"`
	PostBuild_Windows []string `toml:"post_build_windows,omitempty"`
	PostBuild_Linux   []string `toml:"post_build_linux,omitempty"`
	PostBuild_Darwin  []string `toml:"post_build_darwin,omitempty"`

	// Event hooks for PreInstall
	PreInstall         []string `toml:"pre_install,omitempty"`
	PreInstall_Windows []string `toml:"pre_install_windows,omitempty"`
	PreInstall_Linux   []string `toml:"pre_install_linux,omitempty"`
	PreInstall_Darwin  []string `toml:"pre_install_darwin,omitempty"`

	// Event hooks for Install
	CustomInstall         []string `toml:"install,omitempty"`
	CustomInstall_Windows []string `toml:"install_windows,omitempty"`
	CustomInstall_Linux   []string `toml:"install_linux,omitempty"`
	CustomInstall_Darwin  []string `toml:"install_darwin,omitempty"`

	// Event hooks for PostInstall
	PostInstall         []string `toml:"post_install,omitempty"`
	PostInstall_Windows []string `toml:"post_install_windows,omitempty"`
	PostInstall_Linux   []string `toml:"post_install_linux,omitempty"`
	PostInstall_Darwin  []string `toml:"post_install_darwin,omitempty"`

	// Extra include dirs, they'll be converted to differnet buildsystems options:
	// - makefiles: CFLAGS/CXXFLAGS
	// - meson: c_args/cxx_args
	// - cmake: CMAKE_C_FLAGS_INIT/CMAKE_CXX_FLAGS_INIT
	IncludeDirs         []string `toml:"include_dirs,omitempty"`
	IncludeDirs_Windows []string `toml:"include_dirs_windows,omitempty"`
	IncludeDirs_Linux   []string `toml:"include_dirs_linux,omitempty"`
	IncludeDirs_Darwin  []string `toml:"include_dirs_darwin,omitempty"`

	// Extra lib dirs, they'll be converted to different buildsystems options:
	// - makefiles: LDFLAGS
	// - meson: c_link_args/cXX_link_args
	// - cmake: CMAKE_SHARED_LINKER_FLAGS_INIT/CMAKE_MODULE_LINKER_FLAGS_INIT/CMAKE_EXE_LINKER_FLAGS_INIT
	LibDirs         []string `toml:"lib_dirs,omitempty"`
	LibDirs_Windows []string `toml:"lib_dirs_windows,omitempty"`
	LibDirs_Linux   []string `toml:"lib_dirs_linux,omitempty"`
	LibDirs_Darwin  []string `toml:"lib_dirs_darwin,omitempty"`

	// Event hooks for disableDevCache
	DisableDevCache         bool `toml:"disable_dev_cache,omitempty"`
	DisableDevCache_Windows bool `toml:"disable_dev_cache_windows,omitempty"`
	DisableDevCache_Linux   bool `toml:"disable_dev_cache_linux,omitempty"`
	DisableDevCache_Darwin  bool `toml:"disable_dev_cache_darwin,omitempty"`

	// ShortBuildFolder uses a hashed buildtrees folder name on Windows to avoid
	// MSVC MAX_PATH issues with very deep object paths.
	ShortBuildFolder         bool `toml:"short_build_folder,omitempty"`
	ShortBuildFolder_Windows bool `toml:"short_build_folder_windows,omitempty"`
	ShortBuildFolder_Linux   bool `toml:"short_build_folder_linux,omitempty"`
	ShortBuildFolder_Darwin  bool `toml:"short_build_folder_darwin,omitempty"`

	// Configure Options
	Options         []string `toml:"options,omitempty"`
	Options_Windows []string `toml:"options_windows,omitempty"`
	Options_Linux   []string `toml:"options_linux,omitempty"`
	Options_Darwin  []string `toml:"options_darwin,omitempty"`

	// Vars are KEY=VALUE and can only work in current build_config.
	Vars         []string `toml:"vars,omitempty"`
	Vars_Windows []string `toml:"vars_windows,omitempty"`
	Vars_Linux   []string `toml:"vars_linux,omitempty"`
	Vars_Darwin  []string `toml:"vars_darwin,omitempty"`

	// Internal fields
	Ctx         context.Context  `toml:"-"`
	ExprVars    context.ExprVars `toml:"-"`
	DevDep      bool             `toml:"-"`
	HostDev     bool             `toml:"-"`
	PortConfig  PortConfig       `toml:"-"`
	buildSystem buildSystem
	envBackup   envsBackup
}

func (b *BuildConfig) Validate() error {
	// Validate buildsystem.
	name, _, hasVersion, err := b.parseBuildSystem(b.BuildSystem)
	if err != nil {
		return err
	}

	// system_names/system_name and system_name_except are mutually exclusive.
	if (len(b.SystemNames) > 0 || b.SystemName != "") && b.SystemNameExcept != "" {
		return fmt.Errorf("system_names/system_name and system_name_except are mutually exclusive, use one or the other")
	}

	// Check unsupported buildsystem.
	if !slices.Contains(buildSystems, name) {
		return fmt.Errorf("unsupported build system for %s, it should be one of %s", b.BuildSystem, strings.Join(buildSystems, ", "))
	}

	// Validate versioned build system.
	if hasVersion && name != "cmake" && name != "meson" && name != "gyp" {
		return fmt.Errorf("build_system %q does not support version suffix, only cmake, meson and gyp support versions", b.BuildSystem)
	}

	// meson and gyp are provisioned as Python packages (meson/gyp-next), so their
	// versions must be pinned to keep builds reproducible over time.
	if (name == "meson" || name == "gyp") && !hasVersion {
		return fmt.Errorf("build_system %q requires a version for %s, e.g. %q", name, b.PortConfig.PortFile, name+"@x.y.z")
	}

	if name == "pip" && len(b.PythonPackages) == 0 {
		return fmt.Errorf("build_system %q requires python_packages for %s", "pip", b.PortConfig.PortFile)
	}

	// Validate c_standard.
	if strings.TrimSpace(b.CStandard) != "" && !slices.Contains(CStandards, b.CStandard) {
		return fmt.Errorf("c_standard should be one of %s", strings.Join(CStandards, ", "))
	}

	// Validate cxx_standard.
	if strings.TrimSpace(b.CXXStandard) != "" && !slices.Contains(CXXStandards, b.CXXStandard) {
		return fmt.Errorf("cxx_standard should be one of %s", strings.Join(CXXStandards, ", "))
	}

	// Validate toolchain_version for comparing on major.minor.
	if version := strings.TrimSpace(b.ToolchainVersion); version != "" {
		for part := range strings.SplitSeq(version, ".") {
			if _, err := strconv.Atoi(part); err != nil {
				return fmt.Errorf("toolchain_version %q for %s should be dotted numbers like 9.5.0",
					version, b.PortConfig.PortFile)
			}
		}
	}

	return nil
}

func (b *BuildConfig) Clone(repoUrl, repoRef, archiveName string, depth int) (err error) {
	if fileio.PathExists(b.PortConfig.RepoDir) {
		if !fileio.PathExists(filepath.Join(b.PortConfig.RepoDir, ".git")) {
			// Not a git repo: an interrupted clone, or a tree that lost its .git. Fetch it
			// again, but only when that is actually possible:
			//  - a virtual port (empty url) has no remote, its sources are the developer's;
			//  - an archive without a checksum cannot be restored or verified again, so keep
			//    whatever is on disk, which is what happened before this check existed.
			reFetchable := repoUrl != "" && (strings.HasSuffix(repoUrl, ".git") || b.PortConfig.Checksum != "")
			if !reFetchable {
				return nil
			}

			logger.PrintWarning("'%s' is not a git repo, removing %s to fetch it again.", b.PortConfig.nameVersion(), b.PortConfig.RepoDir)
			if err := os.RemoveAll(b.PortConfig.RepoDir); err != nil {
				return fmt.Errorf("failed to remove local repo src dir -> %w", err)
			}
		} else {
			entities, err := os.ReadDir(b.PortConfig.RepoDir)
			if err != nil {
				return fmt.Errorf("failed to check if empty -> %w", err)
			}

			// A clone interrupted before checkout leaves only `.git` behind. That is
			// not a usable worktree, so treat it as empty and fetch it again.
			if len(entities) == 1 && entities[0].Name() == ".git" {
				entities = nil
			}
			if len(entities) > 0 {
				return b.syncExistingSource(repoUrl)
			} else {
				// Remove empty folder to let download or clone again.
				if err := os.RemoveAll(b.PortConfig.RepoDir); err != nil {
					return fmt.Errorf("failed to remove empty src dir -> %w", err)
				}
			}
		}
	}

	// p.PortConfig.nameVersion() may contains "-dev", here must use a clear name@version.
	nameVersion := fmt.Sprintf("%s@%s", b.PortConfig.LibName, b.PortConfig.LibVersion)

	// Try to fetch repo from pkgcache.
	var repoCache pkgcache.RepoCache
	pkgCache := b.Ctx.PkgCache()
	if pkgCache != nil {
		repoCache = pkgCache.GetRepoCache()
	}

	// Restore repo from pkgcache condition:
	// - not offline.
	// - not virtual port.
	// - pkgcache is configured.
	// - current port is one of third-party ports.
	// - checksum is not empty.
	if repoUrl != "" && pkgCache != nil && repoCache != nil {
		cacheKey := b.repoCacheKey(nameVersion)
		repoInfo := pkgcache.RepoInfo{
			RepoDir:     b.PortConfig.RepoDir,
			RepoUrl:     repoUrl,
			RepoRef:     repoRef,
			NameVersion: nameVersion,
			BuildSystem: b.BuildSystem,
			Checksum:    b.PortConfig.Checksum,
		}
		if restored, err := repoCache.Restore(cacheKey, repoInfo, archiveName); err != nil {
			return fmt.Errorf("failed to restore %s from repo cache -> %w", nameVersion, err)
		} else if restored {
			return nil
		}
	}

	// Check offline mode before clone/download repo.
	if b.Ctx.Offline() {
		return fmt.Errorf("source for %s is not available locally and offline mode forbids clone/download",
			b.PortConfig.nameVersion())
	}

	// For git repo, clone it when source dir doesn't exists.
	var trackArchiveAsLocalRepo bool
	if strings.HasSuffix(repoUrl, ".git") {
		// Do clone or download repo.
		nameVersion := b.PortConfig.nameVersion()
		title := fmt.Sprintf("[clone %s]", nameVersion)
		if err := git.NewClone(repoUrl, repoRef, b.PortConfig.RepoDir).
			SetDepth(depth).
			IgnoreSubmodule(b.PortConfig.IgnoreSubmodule).
			IgnoreLFS(b.PortConfig.IgnoreLFS).
			Clone(title, nameVersion); err != nil {
			return err
		}
		// Pin to resolved commit if available (from pre-deploy ref resolution).
		if commit := refs.GetResolvedCommit(b.PortConfig.nameVersion()); commit != "" {
			if err := git.HardReset(b.PortConfig.RepoDir, commit); err != nil {
				return err
			}
		}
	} else if repoUrl != "" {
		logger.Printf(logger.Title, "[fetch repo %s]", b.PortConfig.nameVersion())

		// Check and repair resource.
		archiveName = expr.If(archiveName == "", filepath.Base(repoUrl), archiveName)
		repair := fileio.NewRepair(
			repoUrl,
			b.Ctx.Downloads(),
			archiveName, ".",
			b.PortConfig.RepoDir,
			b.PortConfig.Checksum)

		// Always download prebuilt from source instead of the shared download cache.
		repair.SkipCache(b.buildSystem != nil && b.buildSystem.Name() == "prebuilt")
		if err := repair.CheckAndRepair(b.Ctx); err != nil {
			return err
		}

		// Move extracted files to repo dir.
		entities, err := os.ReadDir(b.PortConfig.RepoDir)
		if err != nil || len(entities) == 0 {
			return fmt.Errorf("failed to find extracted files under repo dir")
		}

		// Move extracted files to repo dir if it's not "include".
		if len(entities) == 1 && entities[0].IsDir() && entities[0].Name() != "include" {
			if err := fileio.FlattenNestedDir(b.PortConfig.RepoDir); err != nil {
				return err
			}
		}

		// Some tests the b.buildSystem may not initialized by initBuildSystem()
		if b.buildSystem != nil {
			// Reset timestamps to avoid autotools "newly created file is older" error.
			if b.buildSystem.Name() == "makefiles" {
				if err := fileio.ResetTimestamps(b.PortConfig.RepoDir); err != nil {
					return err
				}
			}

			// Archive sources under buildtrees are tracked as local git repos for
			// local-change detection in install flow. Delay init until after any
			// generated files (e.g. prebuilt CMakeLists) are created.
			// Skip prebuilt: its files are deleted from buildtrees right after being
			// copied to the package dir, so git init/add is a wast of time.
			trackArchiveAsLocalRepo = b.buildSystem.Name() != "prebuilt" &&
				fileio.IsSubPath(dirs.BuildtreesDir, b.PortConfig.RepoDir)
		}
	}

	// Generate a CMakeLists.txt for prebuilt project.
	cmakeConfigPath := filepath.Join(filepath.Dir(b.PortConfig.PortFile), "cmake_config.toml")
	if cmakeConfigPath != "" && fileio.PathExists(cmakeConfigPath) && b.buildSystem.Name() == "prebuilt" {
		systemName := b.Ctx.Platform().GetToolchain().GetSystemName()
		cmakeConfig, err := pkgcmake.ReadCMakeConfig(cmakeConfigPath, systemName)
		if err != nil {
			return err
		}
		if err := cmakeConfig.GenerateCMakeLists(b.PortConfig.RepoDir, b.PortConfig.LibName, b.PortConfig.LibVersion); err != nil {
			return err
		}
	}

	// Store sources to cache after all internal generated files are ready.
	// For archive sources, cache before initializing local git tracking so the cache
	// stays keyed by the original archive checksum without the generated .git directory.
	// Store repo even checksum is empty, then can fill checksum in port.toml, if you want restore it from pkgcache/repos.
	if repoUrl != "" && repoCache != nil && !pkgCache.IsReadOnly() {
		archiveFile := filepath.Join(b.Ctx.Downloads(), archiveName)
		cacheKey := b.repoCacheKey(nameVersion)
		repoInfo := pkgcache.RepoInfo{
			RepoDir:     b.PortConfig.RepoDir,
			RepoUrl:     repoUrl,
			NameVersion: nameVersion,
			BuildSystem: b.BuildSystem,
		}
		if err := repoCache.Store(cacheKey, repoInfo, archiveFile); err != nil {
			return fmt.Errorf("failed to store repo cache for '%s' -> %w", nameVersion, err)
		}
	}

	// Initialize archive source as local git repo after internal generated files
	// are ready, so they won't be treated as user local modifications.
	if trackArchiveAsLocalRepo {
		if err := git.InitAsLocalRepo(b.PortConfig.RepoDir, b.PortConfig.nameVersion()); err != nil {
			return err
		}
	}

	return nil
}

// repoCacheKey returns the key used to store/restore this port's source in the
// repo cache.
func (b *BuildConfig) repoCacheKey(nameVersion string) string {
	if b.buildSystem != nil && b.buildSystem.Name() == "prebuilt" {
		toolchain := b.Ctx.Platform().GetToolchain()
		return strings.Join([]string{
			toolchain.GetSystemProcessor(),
			strings.ToLower(toolchain.GetSystemName()),
			toolchain.GetName(),
			toolchain.GetVersion(),
			strings.ToLower(b.Ctx.BuildType()),
			nameVersion,
		}, "-")
	}

	return nameVersion
}

func (b *BuildConfig) Clean() error {
	// Skip for none exist folder.
	if !fileio.PathExists(b.PortConfig.RepoDir) {
		return nil
	}

	// Skip for empty folder.
	entities, err := os.ReadDir(b.PortConfig.RepoDir)
	if err != nil {
		return fmt.Errorf("failed to read %s -> %w", b.PortConfig.RepoDir, err)
	}
	if len(entities) == 0 {
		if err := os.RemoveAll(b.PortConfig.RepoDir); err != nil {
			return fmt.Errorf("cannot remove empty folder: %s -> %w", b.PortConfig.RepoDir, err)
		}
		return nil
	}

	if err := git.CleanRepo(b.PortConfig.nameVersion(), b.PortConfig.RepoDir); err != nil {
		return err
	}

	return nil
}

func (b *BuildConfig) ApplyPatches() error {
	if len(b.Patches) > 0 {
		// Apply all patches.
		for _, patch := range b.Patches {
			patch = strings.TrimSpace(patch)
			if patch == "" {
				continue
			}

			// Find patch file to apply.
			portDir := filepath.Dir(b.PortConfig.PortFile)
			patchPath := filepath.Join(portDir, patch)
			if !fileio.PathExists(patchPath) {
				return fmt.Errorf("patch file not exist for %s", patchPath)
			}

			// Apply patch (linux patch or git patch).
			if err := git.ApplyPatch(b.PortConfig.nameVersion(), b.PortConfig.RepoDir, patchPath); err != nil {
				return err
			}

		}
	}

	// Copy files under port dir if they are exist.
	overrideFiles := func(portDir string) error {
		if !fileio.PathExists(b.PortConfig.SrcDir) {
			return nil
		}

		entities, err := os.ReadDir(portDir)
		if err != nil {
			return fmt.Errorf("failed to read port dir: %s", portDir)
		}
		for _, entity := range entities {
			if entity.Name() != "port.toml" &&
				entity.Name() != "cmake_config.toml" &&
				entity.Name() != "README.md" &&
				!strings.Contains(entity.Name(), ".patch") {
				srcFile := filepath.Join(portDir, entity.Name())
				destFile := filepath.Join(b.PortConfig.SrcDir, entity.Name())
				if !fileio.PathExists(destFile) {
					if err := fileio.CopyFile(srcFile, destFile); err != nil {
						return fmt.Errorf("failed to patch files -> %w", err)
					}
				}
			}
		}
		return nil
	}
	portDir := filepath.Dir(b.PortConfig.PortFile)
	if err := overrideFiles(portDir); err != nil {
		return fmt.Errorf("failed to override files from port dir -> %w", err)
	}
	if err := overrideFiles(portDir); err != nil {
		return fmt.Errorf("failed to override files from project port dir -> %w", err)
	}

	return nil
}

func (b *BuildConfig) UpdateSubmodules() error {
	if b.PortConfig.IgnoreSubmodule ||
		!fileio.PathExists(filepath.Join(b.PortConfig.RepoDir, ".gitmodules")) {
		return nil
	}

	title := fmt.Sprintf("[update submodules: %s]", b.PortConfig.nameVersion())
	return git.UpdateSubmodules(title, b.PortConfig.RepoDir)
}

// Can be override by different buildsystems.
func (b *BuildConfig) configureOptions() ([]string, error) {
	return slices.Clone(b.Options), nil
}

// Can be override by different buildsystems.
func (b *BuildConfig) buildOptions() ([]string, error) {
	return nil, nil
}

// Can be override by different buildsystems.
func (b *BuildConfig) installOptions() ([]string, error) {
	return nil, nil
}

func (b *BuildConfig) Install(url, ref, archive string) error {
	// Load port-local vars (KEY=VALUE)
	// so options/envs can reference them via ${VAR}.
	// Fails if a port var shadows an existing global/project variable.
	// Load them before setupEnvs so envs are expanded with these vars.
	if err := b.loadVars(); err != nil {
		return fmt.Errorf("load vars %s -> %w", b.PortConfig.nameVersion(), err)
	}

	// Setup envs.
	b.setupEnvs()
	defer b.rollbackEnvs()

	// Expand variables in options, like ${HOST}, ${SYSROOT} etc.
	b.expandOptions()

	// Apply patches.
	if err := b.buildSystem.ApplyPatches(); err != nil {
		return fmt.Errorf("patch %s -> %w", b.PortConfig.nameVersion(), err)
	}

	// Update submodules if exist and not ignored that configured in port.toml.
	if err := b.buildSystem.UpdateSubmodules(); err != nil {
		return fmt.Errorf("update submodules %s -> %w", b.PortConfig.nameVersion(), err)
	}

	// Configure related steps.
	if !b.buildSystem.configured() {
		if err := b.buildSystem.preConfigure(); err != nil {
			return fmt.Errorf("failed to pre configure %s -> %w", b.PortConfig.nameVersion(), err)
		}
		configureOptions, err := b.buildSystem.configureOptions()
		if err != nil {
			return fmt.Errorf("configure %s -> %w", b.PortConfig.nameVersion(), err)
		}
		if err := b.buildSystem.Configure(configureOptions); err != nil {
			return fmt.Errorf("configure %s -> %w", b.PortConfig.nameVersion(), err)
		}
		if err := b.buildSystem.postConfigure(); err != nil {
			return fmt.Errorf("post configure %s -> %w", b.PortConfig.nameVersion(), err)
		}
	}

	// Build related steps.
	if err := b.buildSystem.preBuild(); err != nil {
		return fmt.Errorf("pre build %s -> %w", b.PortConfig.nameVersion(), err)
	}
	buildOptions, err := b.buildSystem.buildOptions()
	if err != nil {
		return fmt.Errorf("get build options %s -> %w", b.PortConfig.nameVersion(), err)
	}
	if err := b.buildSystem.Build(buildOptions); err != nil {
		return fmt.Errorf("build %s -> %w", b.PortConfig.nameVersion(), err)
	}
	if err := b.buildSystem.postBuild(); err != nil {
		return fmt.Errorf("post build %s -> %w", b.PortConfig.nameVersion(), err)
	}

	// Install related steps.
	if err := b.buildSystem.preInstall(); err != nil {
		return fmt.Errorf("pre install %s -> %w", b.PortConfig.nameVersion(), err)
	}
	installOptions, err := b.buildSystem.installOptions()
	if err != nil {
		return fmt.Errorf("get install options %s -> %w", b.PortConfig.nameVersion(), err)
	}
	if err := b.buildSystem.Install(installOptions); err != nil {
		return fmt.Errorf("install %s -> %w", b.PortConfig.nameVersion(), err)
	}
	if err := b.buildSystem.postInstall(); err != nil {
		return fmt.Errorf("post install %s -> %w", b.PortConfig.nameVersion(), err)
	}

	// Remove la files generated by libtool.
	if err := b.removeLaFiles(b.PortConfig.PackageDir); err != nil {
		return fmt.Errorf("remove libtool archives %s -> %w", b.PortConfig.nameVersion(), err)
	}

	// Fixup pkg config files to use self-locating ${pcfiledir} prefix.
	if err := pc.FixupPkgConfigFile(b.PortConfig.PackageDir, dirs.WorkspaceDir); err != nil {
		return fmt.Errorf("fixup pkg-config\n %w", err)
	}

	// Fixup installed scripts to make them self-locating.
	if err := script.FixupInstalledScripts(b.PortConfig.PackageDir, dirs.TmpDir); err != nil {
		return fmt.Errorf("fixup script self-relocating %s -> %w", b.PortConfig.nameVersion(), err)
	}

	// Fixup ROS/ament/colcon artifacts that bake the transient staging path
	// (parent_prefix_path markers and prefix_chain setup scripts).
	if err := ros.FixupInstalledROS(b.PortConfig.PackageDir, dirs.WorkspaceDir); err != nil {
		return fmt.Errorf("fixup ros artifacts -> %w", err)
	}

	// Generate cmake config files for build systems that don't produce them
	// natively (e.g. makefiles). Prebuilt handles this in its own configure step.
	if b.buildSystem.Name() != "prebuilt" {
		if err := b.generateCMakeConfig(); err != nil {
			return fmt.Errorf("generate cmake config %s -> %w", b.PortConfig.nameVersion(), err)
		}
	}

	// Check cmake config files for absolute workspace paths that make the
	// installed package non-relocatable, and break the reuse of pkgcache.
	features := b.Ctx.Features()
	if features == nil || !features.ShouldIgnoreCheckCMakeAbsPath() {
		if err := pkgcmake.CheckCMakeAbsPaths(b.PortConfig.PackageDir, dirs.WorkspaceDir); err != nil {
			return fmt.Errorf("%s' cmake config files contain absolute workspace paths (non-relocatable) -> %w",
				b.PortConfig.nameVersion(), err)
		}
	}

	return nil
}

// syncExistingSource aligns an existing source tree with the resolved commit
// when it is safe to do so. Local changes are always kept: only an explicit
// --clean-source is allowed to discard them.
func (b *BuildConfig) syncExistingSource(repoUrl string) error {
	commit := ""
	if b.PortConfig.Checksum != "" {
		// An archive tree is already the configured source; nothing to check out.
		if !strings.HasSuffix(repoUrl, ".git") {
			return nil
		}
		commit = b.PortConfig.Checksum
	} else {
		// Pin to resolved commit if available (from pre-deploy ref resolution).
		commit = refs.GetResolvedCommit(b.PortConfig.nameVersion())
	}
	if commit == "" {
		return nil
	}

	// Warning when local source is changed.
	modified, err := git.IsModified(b.PortConfig.RepoDir)
	if err != nil {
		return err
	}
	if modified {
		logger.PrintWarning("%s's source repo has local changes, keeping the current source state. "+
			"Pass --clean-source to discard them.", b.PortConfig.nameVersion())
		return nil
	}

	// Do nothing when the local commit is the same as expected.
	currentCommit, err := git.GetCommitHash(b.PortConfig.RepoDir)
	if err != nil {
		return fmt.Errorf("failed to read current commit of %s -> %w", b.PortConfig.nameVersion(), err)
	}
	if currentCommit == commit {
		return nil
	}

	// ChangeBranch checks the repo is clean before checking out and does not
	// remove untracked or ignored files.
	return git.ChangeBranch(b.PortConfig.nameVersion(), b.PortConfig.RepoDir, commit)
}

func (b *BuildConfig) generateCMakeConfig() error {
	cmakeConfigPath := filepath.Join(filepath.Dir(b.PortConfig.PortFile), "cmake_config.toml")
	if !fileio.PathExists(cmakeConfigPath) {
		return nil
	}

	systemName := b.Ctx.Platform().GetToolchain().GetSystemName()
	cmakeConfig, err := pkgcmake.ReadCMakeConfig(cmakeConfigPath, systemName)
	if err != nil {
		return err
	}

	// If no filenames specified and no components, auto-detect from PackageDir.
	if len(cmakeConfig.Filenames) == 0 && len(cmakeConfig.Components) == 0 {
		if autoConfig := pkgcmake.AutoDetectConfig(b.PortConfig.PackageDir); autoConfig != nil {
			cmakeConfig.Filenames = autoConfig.Filenames
		}
	}

	// Generate CMakeLists.txt directly in PackageDir (where include/, lib/, bin/
	// already exist from the normal install) so that PROJECT_SOURCE_DIR resolves
	// correctly. The cmake build dir stays under BuildDir.
	if err := cmakeConfig.GenerateCMakeLists(b.PortConfig.PackageDir, b.PortConfig.LibName, b.PortConfig.LibVersion); err != nil {
		return err
	}

	// Remove generated scaffolding after cmake install finishes.
	cmakeListsPath := filepath.Join(b.PortConfig.PackageDir, "CMakeLists.txt")
	cmakeDir := filepath.Join(b.PortConfig.PackageDir, "cmake")
	defer func() {
		os.Remove(cmakeListsPath)
		os.RemoveAll(cmakeDir)
	}()

	buildDir := filepath.Join(b.PortConfig.BuildDir, "cmake_generate", "build")
	title := fmt.Sprintf("[generate cmake config %s]", b.PortConfig.nameVersion())

	// cmake configure.
	args := []string{
		"-S", b.PortConfig.PackageDir,
		"-B", buildDir,
		"-DCMAKE_INSTALL_PREFIX=" + b.PortConfig.PackageDir,
	}
	if !b.DevDep && !b.HostDev {
		args = append(args, fmt.Sprintf("-DCMAKE_TOOLCHAIN_FILE=%s/toolchain_file.cmake", dirs.WorkspaceDir))
	}
	exec := b.newExecutor(title, "cmake", args...)
	exec.SetWorkDir(b.PortConfig.PackageDir)
	exec.SetLogPath(b.GetLogPath("cmake-config-configure"))
	if err := exec.Execute(); err != nil {
		return err
	}

	// cmake build.
	exec = b.newExecutor(title, "cmake", "--build", buildDir)
	exec.SetWorkDir(b.PortConfig.PackageDir)
	exec.SetLogPath(b.GetLogPath("cmake-config-build"))
	if err := exec.Execute(); err != nil {
		return err
	}

	// cmake install.
	exec = b.newExecutor(title, "cmake", "--install", buildDir)
	exec.SetWorkDir(b.PortConfig.PackageDir)
	exec.SetLogPath(b.GetLogPath("cmake-config-install"))
	if err := exec.Execute(); err != nil {
		return err
	}

	return nil
}

func (b *BuildConfig) InitBuildSystem() error {
	name, _, _, err := b.parseBuildSystem(b.BuildSystem)
	if err != nil {
		return err
	}

	switch name {
	case "cmake":
		b.buildSystem = NewCMake(b)
	case "makefiles":
		b.buildSystem = NewMakefiles(b)
	case "meson":
		b.buildSystem = NewMeson(b)
	case "b2":
		b.buildSystem = NewB2(b)
	case "gyp":
		b.buildSystem = NewGyp(b)
	case "qmake":
		b.buildSystem = NewQMake(b)
	case "bazel":
		b.buildSystem = NewBazel(b)
	case "prebuilt":
		b.buildSystem = NewPrebuilt(b)
	case "nobuild":
		b.buildSystem = NewNoBuild(b)
	case "pip":
		b.buildSystem = NewPip(b)
	case "custom":
		b.buildSystem = NewCustom(b)
	default:
		return fmt.Errorf("unsupported build system for %s", b.BuildSystem)
	}

	// Merges the platform-specific fields into the BuildConfig struct.
	b.mergeConfig()
	return nil
}

func (b *BuildConfig) CheckTools() []string {
	return b.buildSystem.CheckTools()
}

func (b *BuildConfig) GetLogPath(suffix string) string {
	parentDir := filepath.Dir(b.PortConfig.BuildDir)
	fileName := filepath.Base(b.PortConfig.BuildDir) + fmt.Sprintf("-%s.log", suffix)
	return filepath.Join(parentDir, fileName)
}

func (b *BuildConfig) Configured() bool {
	return b.buildSystem.configured()
}

func (p *PortConfig) IsThirdParty() bool {
	return fileio.PathExists(dirs.GetPortPath(p.LibName, p.LibVersion))
}

// pythonEnvChecker is implemented by build systems that need the host venv.
type pythonEnvChecker interface {
	pythonEnvRequired() bool
}

func (b *BuildConfig) PythonEnvRequired() bool {
	if b.buildSystem == nil {
		return false
	}
	if required, ok := b.buildSystem.(pythonEnvChecker); ok {
		return required.pythonEnvRequired()
	}
	return false
}

// newExecutor create new executor, passing in the port environment variables.
func (b *BuildConfig) newExecutor(title, command string, args ...string) *cmd.Executor {
	executor := cmd.NewExecutor(title, command, args...)

	for _, env := range b.Envs {
		key, value, ok := strings.Cut(env, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}

		// setupEnvs already applied this env, only override when the
		// inherited merged value doesn't contain it.
		value = b.expandVariables(strings.TrimSpace(value))
		if strings.Contains(os.Getenv(key), value) {
			continue
		}
		executor.SetEnv(key, value)
	}

	return executor
}

func (b *BuildConfig) defaultBuildTools() []string {
	tools := slices.Clone(b.BuildTools)
	if strings.HasPrefix(b.BuildSystem, "cmake") {
		tools = append(tools, b.BuildSystem)
	} else {
		tools = append(tools, "git", "cmake")
	}
	return tools
}

func (b *BuildConfig) buildLibraryType() libraryType {
	var libraryType libraryType
	if b.BuildShared == nil && b.BuildStatic == nil {
		libraryType.shared = true
	} else {
		if b.BuildShared != nil {
			libraryType.shared = *b.BuildShared
		}
		if b.BuildStatic != nil {
			libraryType.static = *b.BuildStatic
		}
	}
	return libraryType
}

func (b *BuildConfig) parseBuildSystem(buildSystem string) (name, version string, hasVersion bool, err error) {
	buildSystem = strings.TrimSpace(buildSystem)
	if buildSystem == "" {
		return "", "", false, fmt.Errorf("build_system is empty for %s, it should be one of %s",
			b.PortConfig.PortFile, strings.Join(buildSystems, ", "))
	}

	if strings.Count(buildSystem, "@") > 1 {
		return "", "", false, fmt.Errorf("invalid build_system format: %q", buildSystem)
	}

	name, version, hasVersion = strings.Cut(buildSystem, "@")
	name = strings.TrimSpace(name)
	version = strings.TrimSpace(version)
	if hasVersion && version == "" {
		return "", "", false, fmt.Errorf("invalid build_system format: %q", buildSystem)
	}

	return name, version, hasVersion, nil
}

// loadVars parses the build config's KEY=VALUE vars into a clone of ExprVars,
// so options/envs/hooks can reference them via ${VAR}.
func (b *BuildConfig) loadVars() error {
	if len(b.Vars) == 0 {
		return nil
	}

	// Work on a clone so partial population never mutates the shared
	// port-level ExprVars. A conflict leaves the clone discarded.
	cloned := b.ExprVars.Clone()
	for _, item := range b.Vars {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		if key == "" {
			continue
		}

		// A port-local var must not same as a variable that already exists.
		if _, exists := cloned.Lookup(key); exists {
			return fmt.Errorf("port var %q in %s conflicts with an existing variable; rename it", key, b.PortConfig.PortFile)
		}

		value := strings.TrimSpace(parts[1])
		value = strings.Trim(value, `"`)
		value = cloned.Expand(value)
		cloned.Put(key, value)
	}
	b.ExprVars = cloned
	return nil
}

// expandOptions Replace placeholders with real paths and values.
func (b *BuildConfig) expandOptions() {
	// Remove cross compile args when build in dev mode.
	if b.DevDep {
		crossArgs := []string{
			"${HOST}",
			"${SYSTEM_NAME}",
			"${SYSTEM_PROCESSOR}",
			"${SYSROOT}",
			"${CROSSTOOL_PREFIX}",
		}
		b.Options = slices.DeleteFunc(b.Options, func(argument string) bool {
			for _, item := range crossArgs {
				if strings.Contains(argument, item) {
					return true
				}
			}
			return false
		})
	}

	// Expand placeholders.
	for index, argument := range b.Options {
		b.Options[index] = b.ExprVars.Expand(argument)
	}
}

// expandVariables expands placeholder variables in the given string and returns the result.
// Placeholders like ${CC}, ${CXX}, ${SYSROOT}, etc. are replaced with actual values.
func (b *BuildConfig) expandVariables(content string) string {
	toolchain := b.Ctx.Platform().GetToolchain()
	rootfs := b.Ctx.Platform().GetRootFS()

	// Replace ${CC}, ${CXX}, ${HOST_CC} for compiler paths.
	var ccValue, cxxValue strings.Builder
	ccValue.WriteString(toolchain.GetCC())
	cxxValue.WriteString(toolchain.GetCXX())

	if !b.DevDep && rootfs != nil {
		for _, flag := range toolchain.RuntimeFlags() {
			fmt.Fprintf(&ccValue, " %s", flag)
			fmt.Fprintf(&cxxValue, " %s", flag)
		}
	}
	content = strings.ReplaceAll(content, "${CC}", ccValue.String())
	content = strings.ReplaceAll(content, "${CXX}", cxxValue.String())

	content = b.ExprVars.Expand(content)
	return content
}

// msvcEnvs provider the MSVC environment variables required by msys2.
func (b *BuildConfig) msvcEnvs() (string, error) {
	// Append args if exist.
	var args []string
	var appendEnv = func(envKey, envValue string) {
		if envValue != "" {
			args = append(args, fmt.Sprintf(`%s="%s"`, envKey, envValue))
		}
	}

	var cflags, cxxflags, ldflags []string

	// Set CFLAGS/CXXFLAGS/LDFLAGS.
	targetDir := filepath.Join(b.PortConfig.StagingDir, b.PortConfig.LibraryDir)
	var appendIncludeDir = func(includeDir string) {
		includeDir = fileio.ToCygpath(includeDir)
		includeFlag := "-isystem " + includeDir
		cflags = append(cflags, includeFlag)
		cxxflags = append(cxxflags, includeFlag)
	}
	var appendLibDir = func(libdir string) {
		libdir = fileio.ToCygpath(libdir)
		lFlag := "-L" + libdir
		rFlag := "-Wl,-rpath-link," + libdir

		// Add -L/rpath-link flag.
		if !slices.Contains(ldflags, lFlag) {
			ldflags = append(ldflags, lFlag)
		}
		if !slices.Contains(ldflags, rFlag) {
			ldflags = append(ldflags, rFlag)
		}
	}

	var (
		toolchain = b.Ctx.Platform().GetToolchain()
		rootfs    = b.Ctx.Platform().GetRootFS()
	)

	// sysroot and tmp dir.
	if b.DevDep || b.HostDev {
		// Append CFLAGS/CXXFLAGS/LDFLAGS
		appendIncludeDir(filepath.Join(targetDir, "include"))
		appendLibDir(filepath.Join(targetDir, "lib"))
	} else if rootfs != nil {
		// Update CFLAGS/CXXFLAGS
		sysrootDir := rootfs.GetAbsDir()
		appendIncludeDir(filepath.Join(targetDir, "include"))
		for _, dir := range rootfs.GetIncludeDirs() {
			appendIncludeDir(filepath.Join(sysrootDir, dir))
		}

		// Append LDFLAGS
		appendLibDir(filepath.Join(targetDir, "lib"))
		for _, dir := range rootfs.GetLibDirs() {
			appendLibDir(filepath.Join(sysrootDir, dir))
		}
	}
	appendEnv("CFLAGS", strings.Join(cflags, " "))
	appendEnv("CXXFLAGS", strings.Join(cxxflags, " "))
	appendEnv("LDFLAGS", strings.Join(ldflags, " "))

	// pkg-config
	var (
		configPaths   []string
		configLibDirs []string
		pathDivider   string
	)
	configPaths = []string{
		fileio.ToCygpath(filepath.Join(targetDir, "lib", "pkgconfig")),
		fileio.ToCygpath(filepath.Join(targetDir, "share", "pkgconfig")),
	}
	pathDivider = ":"

	// Set merged pkgconfig envs.
	appendEnv("PKG_CONFIG_PATH", strings.Join(configPaths, pathDivider))
	appendEnv("PKG_CONFIG_LIBDIR", strings.Join(configLibDirs, pathDivider))

	// Load MSVC environment variables.
	msvcEnvs, err := toolchains.ReadMSVCEnvs(toolchain)
	if err != nil {
		return "", err
	}

	// Append MSVC related envs.
	parts := strings.Split(os.Getenv("PATH"), ";")
	msvcPaths := strings.Split(msvcEnvs["PATH"], ";")
	parts = append(parts, msvcPaths...)
	for index, path := range parts {
		parts[index] = fileio.ToCygpath(path)
	}
	appendEnv("PATH", fmt.Sprintf("%s:${PATH}", strings.Join(parts, ":")))
	appendEnv("INCLUDE", msvcEnvs["INCLUDE"])
	appendEnv("LIB", msvcEnvs["LIB"])

	// In Windows, ccache cannot work with MSVC normally when build makefiles projects,
	// because MSYS2 shell cannot execute "ccache cl.exe" properly.
	appendEnv("CC", toolchain.GetCC())
	appendEnv("CXX", toolchain.GetCXX())

	// libtool (makefiles projects) only understands GNU-style ar and does not
	// support MSVC's lib.exe. Override AR with MSYS2's GNU ar so static
	// libraries can be created from MSVC-generated COFF objects.
	appendEnv("AR", "ar")

	return strings.Join(args, " "), nil
}

// removeLaFiles remove la files generated by libtool.
func (b *BuildConfig) removeLaFiles(root string) error {
	if !fileio.PathExists(root) {
		return nil
	}

	return filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".la" {
			return nil
		}
		return os.Remove(path)
	})
}
