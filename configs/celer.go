package configs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/envs"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/logger"
	"github.com/celer-pkg/celer/pkgcache/filesystem"
	"github.com/celer-pkg/celer/pkgcache/minio"

	"github.com/BurntSushi/toml"
)

const (
	defaultPortsRepoUrl   = "https://github.com/celer-pkg/celer-ports.git"
	defaultPortRepoBranch = ""
)

// InitOption is the option for InitWithOptions.
type InitOption struct {
	SkipPlatform bool
	SkipProject  bool
	SkipPkgCache bool
}

var Version = "v0.0.0" // It would be set by build script.

// cpuCount is the CPU budget available to this process. Unlike runtime.NumCPU(),
// GOMAXPROCS(0) also honors a cgroup CPU quota (Go 1.25+) and the GOMAXPROCS
// environment variable, so builds in containers and CI do not oversubscribe the host.
func cpuCount() int {
	return runtime.GOMAXPROCS(0)
}

func NewCeler() *Celer {
	// Make sure build env is clean.
	envs.CleanEnv()

	// Clear metadata caches from previous invocations.
	ResetMetaCache()

	celer := &Celer{
		configData: configData{
			Main: Main{
				Jobs:      max(1, cpuCount()-1),
				BuildType: "Release",
			},
		},
	}
	celer.platform.ctx = celer
	celer.project.ctx = celer

	return celer
}

// ================================ Proxy ================================ //

type Proxy struct {
	Host   string `toml:"host"`
	Port   int    `toml:"port"`
	Remove bool   `toml:"-"`
}

// ================================ features ============================= //

type features struct {
	IgnoreCheckCMakeAbsPath bool `toml:"ignore_check_cmake_abs_path"`
}

func (i features) ShouldIgnoreCheckCMakeAbsPath() bool {
	return i.IgnoreCheckCMakeAbsPath
}

// ================================ configData ============================ //

type configData struct {
	Main     Main      `toml:"main"`
	Proxy    *Proxy    `toml:"proxy,omitempty"`
	PkgCache *PkgCache `toml:"pkgcache,omitempty"`
	CCache   *CCache   `toml:"ccache,omitempty"`
	Features *features `toml:"features,omitempty"`
}

// ================================ Main ================================= //

type Main struct {
	ConfUrl   string `toml:"conf_url"`
	Project   string `toml:"project"`
	Platform  string `toml:"platform"`
	BuildType string `toml:"build_type"`
	Downloads string `toml:"downloads,omitempty"`
	Jobs      int    `toml:"jobs"`
	Verbose   bool   `toml:"verbose"`
	Offline   bool   `toml:"offline"`
}

// ================================ Celer ================================ //

type Celer struct {
	configData

	// Internal fields.
	platform Platform
	project  Project
	exprVars context.ExprVars
	devCache *DevCache
}

// Init initializes celer with default options.
func (c *Celer) Init() error {
	return c.InitWithOptions(InitOption{})
}

// InitWithOptions initializes celer with options.
func (c *Celer) InitWithOptions(opts InitOption) error {
	return c.InitWithPlatform(c.Main.Platform, opts)
}

// InitWithPlatform initializes celer with platform.
func (c *Celer) InitWithPlatform(platform string, opts InitOption) error {
	configPath := filepath.Join(dirs.WorkspaceDir, "celer.toml")
	if !fileio.PathExists(configPath) {
		// Create conf dir if not exists.
		if err := os.MkdirAll(filepath.Dir(configPath), os.ModePerm); err != nil {
			return err
		}

		// Use all CPU cores for CI, otherwise use all cores except 1 to avoid blocking UI.
		var jobs int
		if _, ok := os.LookupEnv("GITHUB_ACTIONS"); ok {
			jobs = cpuCount()
			fmt.Printf("-- GITHUB_ACTIONS: jobs: %d\n", jobs)
		} else {
			jobs = max(1, cpuCount()-1)
		}

		// Default global values. A new workspace builds with the toolchain of this machine
		// unless a platform is configured right away.
		c.Main = Main{
			Platform:  NativePlatform,
			BuildType: "release",
			Downloads: "",
			Jobs:      jobs,
			Offline:   false,
			Verbose:   false,
		}

		// Set platform and init platform if specified. A native platform has no file to
		// load; detectNativePlatform() below sets it up instead.
		if platform != "" {
			c.Main.Platform = platform
			if !c.IsNativePlatform() {
				if err := c.platform.Init(c.Main.Platform); err != nil {
					// Skip platform init if platform not exist.
					if errors.Is(err, errors.ErrPlatformNotExist) && opts.SkipPlatform {
						c.Main.Platform = ""
						return nil
					}
					return err
				}
			}
		}

		// Marshal after the platform is resolved, so the file records the platform this
		// workspace actually starts on instead of the native placeholder.
		bytes, err := toml.Marshal(c)
		if err != nil {
			return fmt.Errorf("failed to marshal conf -> %w", err)
		}

		if err := os.WriteFile(configPath, bytes, os.ModePerm); err != nil {
			return err
		}

		// A new workspace has no project yet: it starts with the built-in default one.
		c.project = Project{Name: DefaultProjectName, ctx: c}
	} else {
		// Read celer conf.
		bytes, err := os.ReadFile(configPath)
		if err != nil {
			return fmt.Errorf("failed to read conf -> %w", err)
		}
		if err := toml.Unmarshal(bytes, c); err != nil {
			return fmt.Errorf("failed to unmarshal conf -> %w", err)
		}

		// Normalize path separators to forward slashes.
		c.Main.Downloads = filepath.ToSlash(c.Main.Downloads)
		if c.configData.CCache != nil {
			c.configData.CCache.Dir = filepath.ToSlash(c.configData.CCache.Dir)
		}
		if c.configData.PkgCache != nil && c.configData.PkgCache.FS != nil {
			c.configData.PkgCache.FS.Dir = filepath.ToSlash(c.configData.PkgCache.FS.Dir)
		}

		// Use lower case build type in celer as default.
		c.Main.BuildType = strings.ToLower(c.Main.BuildType)

		// Set platform and init platform if specified. A native platform has no file to
		// load; detectNativePlatform() below sets it up instead.
		if platform != "" {
			c.Main.Platform = platform
		}
		if c.Main.Platform == "" {
			// An empty platform is not a platform: native has to say so explicitly.
			if !opts.SkipPlatform {
				return fmt.Errorf("platform is not configured -> run 'celer configure --platform=<name>' for a platform under conf/platforms -> the <name> can also be 'native' to auto-detect local toolchain")
			}
			return nil
		}
		if !c.IsNativePlatform() {
			if err := c.platform.Init(c.Main.Platform); err != nil {
				// Skip platform init if platform not exist.
				if errors.Is(err, errors.ErrPlatformNotExist) && opts.SkipPlatform {
					c.Main.Platform = ""
					return nil
				}
				return err
			}
		}

		// Init project with project name.
		if c.Main.Project != "" {
			if err := c.project.Init(c, c.Main.Project); err != nil {
				// Skip project init if project not exist.
				if errors.Is(err, errors.ErrProjectNotExist) && opts.SkipProject {
					c.Main.Project = ""
					return nil
				}
				return err
			}
		} else {
			// Init project with default name.
			c.project.ctx = c
			c.project = Project{Name: DefaultProjectName}
		}

		// Validate package cache.
		if c.configData.PkgCache != nil {
			// fs and minio backends are mutually exclusive.
			if c.configData.PkgCache.Minio != nil && c.configData.PkgCache.FS != nil {
				return fmt.Errorf("can not provide both minio and fs for pkgcache in celer.toml")
			}

			if c.configData.PkgCache.Minio != nil {
				if err := c.configData.PkgCache.Minio.Validate(); err != nil {
					return fmt.Errorf("failed to validate pkgcache.minio -> %w", err)
				}
			}

			if c.configData.PkgCache.FS != nil {
				if err := c.configData.PkgCache.FS.Validate(); err != nil {
					return fmt.Errorf("failed to validate pkgcache.fs -> %w", err)
				}
			}

			if !opts.SkipPkgCache {
				if err := c.initPkgCache(); err != nil {
					return fmt.Errorf("failed to init pkgcache -> %w", err)
				}
			}
		}

		// Setup ccache.
		if c.configData.CCache != nil {
			if err := c.configData.CCache.Setup(); err != nil {
				return err
			}
		}
	}

	// A native platform is built with the toolchain of this machine: gcc on PATH on
	// Linux, MSVC located through vswhere on Windows. It has no conf/platforms file.
	if c.IsNativePlatform() {
		if err := c.detectNativePlatform(); err != nil {
			return err
		}
	} else if c.platform.Toolchain != nil {
		c.platform.Toolchain.toolchain = toolchains.NewToolchain(
			c,
			c.platform.Toolchain.Name,
			c.platform.Toolchain.Infos,
			c.platform.Toolchain.BuildTools,
			c.platform.Toolchain.BuildFlags,
		)
	}

	// Detected windows kit.
	if runtime.GOOS == "windows" {
		var windowsKit WindowsKit
		if err := windowsKit.Detect(&c.platform.Toolchain.MSVC); err != nil {
			return fmt.Errorf("failed to detect celer.windows_kit.\n -> %w", err)
		}
		c.platform.WindowsKit = &windowsKit
	}

	if c.platform.Toolchain == nil {
		panic("Toolchain should not be empty, it may specified in platform or automatically detected.")
	}

	// Set global proxy.
	if c.configData.Proxy != nil {
		os.Setenv("all_proxy", fmt.Sprintf("http://%s:%d", c.configData.Proxy.Host, c.configData.Proxy.Port))
	} else {
		os.Unsetenv("all_proxy")
	}

	if c.Main.Offline {
		logger.Printf(logger.Warning, "\n================ WARNING: You're in offline mode currently! ================\n")
	}

	// Must init at the end of InitWithPlatform, because it depends on the celer fields.
	c.exprVars.Init(c)

	// Expose the Windows SDK so ports can pass SDK paths as CMake cache
	// variables while CMAKE_FIND_ROOT_PATH_MODE_* stays ONLY.
	if c.platform.WindowsKit != nil {
		windowsKit := c.platform.WindowsKit
		includeRoot := filepath.Join(windowsKit.InstalledDir, "Include", windowsKit.Version)
		systemProcessor := strings.ToLower(c.platform.Toolchain.SystemProcessor)
		arch := "x64"

		switch systemProcessor {
		case "x86_64", "amd64":
			arch = "x64"
		case "aarch64", "arm64":
			arch = "arm64"
		case "i686", "x86":
			arch = "x86"
		default:
			return fmt.Errorf("unknown system processor: %s", systemProcessor)
		}

		c.exprVars.Put("WINDOWS_SDK_DIR", filepath.ToSlash(windowsKit.InstalledDir))
		c.exprVars.Put("WINDOWS_SDK_VERSION", windowsKit.Version)
		c.exprVars.Put("WINDOWS_SDK_INCLUDE_DIR", filepath.ToSlash(filepath.Join(includeRoot, "um")))
		c.exprVars.Put("WINDOWS_SDK_SHARED_INCLUDE_DIR", filepath.ToSlash(filepath.Join(includeRoot, "shared")))
		c.exprVars.Put("WINDOWS_SDK_LIB_DIR", filepath.ToSlash(filepath.Join(windowsKit.InstalledDir, "Lib", windowsKit.Version, "um", arch)))
	}

	// Load project-level variables to exprVars.
	c.loadProjectVars()

	// Used to cache local dev artifacts.
	c.devCache = NewDevCache(c)

	// Clone ports repo if empty.
	if err := c.clonePorts(); err != nil {
		return err
	}

	return nil
}

func (c *Celer) Deploy(force, strip, dryRun bool) error {
	if err := c.project.deploy(force, dryRun); err != nil {
		return fmt.Errorf("failed to deploy -> %w", err)
	}

	if strip && !dryRun {
		if err := c.Strip(); err != nil {
			return fmt.Errorf("failed to strip deployed binaries -> %w", err)
		}
	}

	return nil
}

const NativePlatform = "native"

func (c *Celer) IsNativePlatform() bool {
	return strings.EqualFold(strings.TrimSpace(c.Main.Platform), NativePlatform)
}

func (c *Celer) detectNativePlatform() error {
	// Reset configured platorm fields.
	c.platform.Name = ""
	c.platform.RootFS = nil
	c.platform.WindowsKit = nil
	c.platform.setupDone = false

	var toolchain = Toolchain{ctx: c}
	if err := toolchain.Detect(""); err != nil {
		return fmt.Errorf("detect celer.toolchain -> %w", err)
	}
	c.platform.Toolchain = &toolchain
	c.platform.Toolchain.SystemName = runtime.GOOS
	c.platform.Toolchain.SystemProcessor = expr.FormatProcessor(runtime.GOARCH)

	switch runtime.GOOS {
	case "windows":
		switch c.platform.Toolchain.Name {
		case "msvc", "clang", "clang-cl":
			c.platform.Name = "x86_64-windows"
		default:
			return fmt.Errorf("unsupported toolchian %s", c.platform.Toolchain.Name)
		}

	case "linux":
		// Name it after the host it actually targets, not a fixed x86_64 string.
		c.platform.Name = c.platform.Toolchain.SystemProcessor + "-linux"

	default:
		return fmt.Errorf("unsupported operating system: %s", runtime.GOOS)
	}

	return nil
}

func (c *Celer) CreatePlatform(platformName string) error {
	// Clean platform name.
	platformName = strings.TrimSpace(platformName)
	platformName = strings.TrimSuffix(platformName, ".toml")

	if platformName == "" {
		return fmt.Errorf("platform name is empty")
	}
	if platformName == NativePlatform {
		return fmt.Errorf("%q is reserved for the toolchain detected on this machine, no platform file is needed", NativePlatform)
	}

	// Create platform file.
	platformPath := filepath.Join(dirs.ConfPlatformsDir, platformName+".toml")
	var platform Platform
	if err := platform.Write(platformPath); err != nil {
		return err
	}

	return nil
}

func (c *Celer) CreateProject(projectName string) error {
	projectName, err := CleanProjectName(projectName)
	if err != nil {
		return err
	}

	// Create project file.
	projectPath := dirs.GetProjectPath(projectName)
	var project = Project{PortsBaseline: "master"}
	if err := project.Write(projectPath, false); err != nil {
		return err
	}

	return nil
}

func (c *Celer) CreatePort(nameVersion string) error {
	parts := strings.Split(nameVersion, "@")
	if len(parts) != 2 {
		return fmt.Errorf("invalid port name version")
	}

	portDir := dirs.GetPortDir(parts[0], parts[1])
	if err := os.MkdirAll(portDir, os.ModePerm); err != nil {
		return err
	}

	var port Port
	portPath := filepath.Join(portDir, "port.toml")
	if err := port.Write(portPath); err != nil {
		return err
	}
	return nil
}

func (c *Celer) CloneConf(url, ref string, force bool) error {
	if err := buildtools.CheckTools(c, "git"); err != nil {
		return err
	}

	// Empty --url fallback to local conf repo's url.
	url = strings.TrimSpace(url)
	if url == "" {
		url = c.ConfRepoUrl()
	}
	if url == "" {
		return fmt.Errorf("conf repo url is empty -> run 'celer init --url=<conf repo>'")
	}

	confDir := filepath.Join(dirs.WorkspaceDir, "conf")
	if fileio.PathExists(confDir) {
		modified, err := git.IsModified(confDir)
		if err != nil {
			return err
		}
		if modified && !force {
			return fmt.Errorf("conf repo has local modifications, update is skipped ... 🚩 you can try with --force/-f 🚩")
		}

		if err := git.UpdateRepo("conf repo", confDir, url, ref, force); err != nil {
			return fmt.Errorf("update conf repo -> %w", err)
		}
	} else {
		// Clone conf repo.
		if err := git.NewClone(url, ref, confDir).
			IgnoreSubmodule(true).
			Clone("[clone conf repo]", "conf repo"); err != nil {
			return fmt.Errorf("clone conf repo -> %w", err)
		}
	}

	if err := c.readOrCreate(); err != nil {
		return err
	}

	c.Main.ConfUrl = url
	if err := c.save(); err != nil {
		return err
	}

	return nil
}

// GetProjectName this a tiny api to read project's name from celer.toml directly.
func (c *Celer) GetProjectName() string {
	configPath := filepath.Join(dirs.WorkspaceDir, "celer.toml")
	if !fileio.PathExists(configPath) {
		return ""
	}
	var cfg struct {
		Main Main `toml:"main"`
	}
	if _, err := toml.DecodeFile(configPath, &cfg); err != nil {
		return ""
	}
	return cfg.Main.Project
}

// initPkgCache populates repoCache, artifactCache and downloadCache on PkgCache.
func (c *Celer) initPkgCache() error {
	if c.configData.PkgCache == nil {
		return nil
	}

	if c.configData.PkgCache.Minio != nil {
		cacheConfigs, err := minio.InitPkgCache(c)
		if err != nil {
			return err
		}
		c.configData.PkgCache.clientCache = cacheConfigs.ClientCache
		c.configData.PkgCache.downloadCache = cacheConfigs.DownloadCache
		c.configData.PkgCache.repoCache = cacheConfigs.RepoCache
		c.configData.PkgCache.artifactCache = cacheConfigs.AritifactCache
		c.configData.PkgCache.pythonWheelCache = cacheConfigs.PythonWheelCache
	} else if c.configData.PkgCache.FS != nil {
		cacheConfigs := filesystem.InitPkgCache(c)
		c.configData.PkgCache.clientCache = cacheConfigs.ClientCache
		c.configData.PkgCache.downloadCache = cacheConfigs.DownloadCache
		c.configData.PkgCache.repoCache = cacheConfigs.RepoCache
		c.configData.PkgCache.artifactCache = cacheConfigs.AritifactCache
		c.configData.PkgCache.pythonWheelCache = cacheConfigs.PythonWheelCache
	}

	return nil
}

func (c *Celer) PortsRepoUrl() string {
	portsRepo := os.Getenv("CELER_PORTS_REPO")
	if portsRepo != "" {
		return portsRepo
	}

	return defaultPortsRepoUrl
}

func (c *Celer) clonePorts() error {
	var cloneRequired bool

	portsDir := filepath.Join(dirs.WorkspaceDir, "ports")
	if !fileio.PathExists(portsDir) {
		cloneRequired = true
	} else {
		entities, err := os.ReadDir(portsDir)
		if err != nil {
			return err
		}

		if len(entities) == 0 {
			cloneRequired = true
		}
	}

	if cloneRequired {
		// Remove ports dir before clone it.
		if err := os.RemoveAll(portsDir); err != nil {
			return err
		}

		// Clone ports repo.
		if c.Main.Offline {
			return fmt.Errorf("offline is on, cloning ports is aborted")
		}

		portsRepoUrl := c.PortsRepoUrl()
		if err := fileio.CheckAccessible(portsRepoUrl); err != nil {
			return fmt.Errorf("%s is not accessible, cloning ports is aborted -> %w", portsRepoUrl, err)
		}

		// Make sure git available.
		if err := buildtools.CheckTools(c, "git"); err != nil {
			return err
		}

		// The ports repo is a plain config repository too, so never recurse into
		// submodules (keeps the historic clone behaviour).
		if err := git.NewClone(portsRepoUrl, defaultPortRepoBranch, portsDir).IgnoreSubmodule(true).
			Clone("[clone ports]", "ports repo"); err != nil {
			return err
		}
	}

	return nil
}

// loadProjectVars loads project-level variables into global ExprVars.
func (c *Celer) loadProjectVars() {
	// Infer PYTHON_VERSION (e.g. "3.12") from the project's [python] config before
	// expanding project vars, which may reference it. Falls back to the system
	// Python the venv is created from.
	c.exprVars.Put("PYTHON_VERSION", c.targetPythonMinorVersion())

	for _, item := range c.project.Vars {
		parts := strings.Split(item, "=")
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		if key == "" {
			continue
		}

		// PYTHON_VERSION is always derived from [python]; users cannot set it.
		if key == "PYTHON_VERSION" {
			logger.Printf(logger.Warning, "ignoring PYTHON_VERSION in project vars, it is derived from [python] version")
			continue
		}

		value := strings.TrimSpace(parts[1])
		value = strings.Trim(value, `"`)
		value = c.exprVars.Expand(value)
		c.exprVars.Put(key, value)
	}
}
