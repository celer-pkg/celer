package configs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildsystems"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/logger"

	"github.com/BurntSushi/toml"
)

var (
	// visitedPorts tracks ports visited during dependency-tree traversal so
	// each port is processed at most once even when it appears under many parents.
	visitedPorts = map[string]bool{}

	// clonedPorts tracks which ports have already been cloned during a single
	// cloneAllRepos invocation, to avoid redundant Init() + Clone() calls.
	clonedPorts = map[string]bool{}

	// deployedPorts tracks which ports have already been synced to the device
	// during a single deploy run, so a shared dependency is not rsynced once per parent.
	deployedPorts = map[string]bool{}
)

type InstallOptions struct {
	Force           bool
	Recursive       bool
	Prefer          InstallPrefer
	StagingDir      string
	CleanSource     bool
	Deploy          bool
	SourcesPrepared bool // Sources, build tools, and meta were prepared for this install tree before compilation.
}

type RemoveOptions struct {
	Purge      bool
	Recursive  bool
	BuildCache bool
}

type Package struct {
	Url             string `toml:"url"`
	Ref             string `toml:"ref"`
	Checksum        string `toml:"checksum,omitempty"`
	Depth           int    `toml:"depth,omitempty,omitzero"`
	Archive         string `toml:"archive,omitempty"`
	SrcDir          string `toml:"src_dir,omitempty"`
	IgnoreSubmodule bool   `toml:"ignore_submodule,omitempty"`
	IgnoreLFS       bool   `toml:"ignore_lfs,omitempty"`
	BuildTool       bool   `toml:"build_tool,omitempty"`
	NoInstall       bool   `toml:"no_install,omitempty"`
}

type Port struct {
	Package      Package                    `toml:"package"`
	BuildConfigs []buildsystems.BuildConfig `toml:"build_configs"`

	// Internal fields.
	Name          string                    `toml:"-"`
	Version       string                    `toml:"-"`
	Parent        string                    `toml:"-"`
	DevDep        bool                      `toml:"-"` // Whether the port is a dev_dependences.
	HostDep       bool                      `toml:"-"` // Whether the port is a dependencies of a dev_dependencies.
	MatchedConfig *buildsystems.BuildConfig `toml:"-"`
	PackageDir    string                    `toml:"-"`
	InstalledDir  string                    `toml:"-"`

	ctx                        context.Context
	portFile                   string
	traceFile                  string
	metaFile                   string
	installReport              *installReport
	exprVars                   context.ExprVars
	sourceModified             bool
	pkgCacheStoreSkippedReason string
}

func (p Port) NameVersion() string {
	return p.Name + "@" + p.Version
}

// visitedKey is the key used in visitedPorts to dedupe per-command processing.
func (p Port) visitedKey() string {
	return visitedKeyOf(p.NameVersion(), p.DevDep, p.HostDep)
}

// visitedKeyOf builds the dedupe key for a port with the given dev/host flags.
func visitedKeyOf(nameVersion string, devDep, hostDep bool) string {
	return expr.If(devDep || hostDep, nameVersion+"[dev]", nameVersion)
}

func (p *Port) Init(ctx context.Context, nameVersion string) error {
	p.ctx = ctx
	p.exprVars = ctx.ExprVars().Clone()

	// Validate name and version.
	nameVersion = strings.ReplaceAll(nameVersion, "`", "")
	parts := strings.Split(nameVersion, "@")
	if len(parts) != 2 {
		return fmt.Errorf("port name and version are invalid %s", nameVersion)
	}

	// Parse name and version.
	p.Name = parts[0]
	p.Version = parts[1]

	// Choose the right port file.
	portFile, err := p.resolveProjectPort(ctx.Project().GetName(), parts[0], parts[1])
	if err != nil {
		if errors.Is(err, errors.ErrPortNotFound) {
			if p.Parent != "" {
				return fmt.Errorf("%w for %s in %s", errors.ErrPortNotFound, nameVersion, p.Parent)
			}
			return fmt.Errorf("%w for %s", errors.ErrPortNotFound, nameVersion)
		}
		return err
	}
	p.portFile = portFile

	// Decode TOML.
	bytes, err := os.ReadFile(p.portFile)
	if err != nil {
		return fmt.Errorf("failed to read %s -> %w", p.portFile, err)
	}
	if err := toml.Unmarshal(bytes, p); err != nil {
		return fmt.Errorf("failed to unmarshal %s -> %w", p.portFile, err)
	}

	// Propagate build_tool flag: build_tool ports are always built natively on
	// the host, so both DevDep and HostDep are set to keep the invariant that
	// HostDep=true implies DevDep=true.
	if p.Package.BuildTool {
		p.DevDep = true
		p.HostDep = true
	}

	// Convert build type to lowercase for all build configs.
	for index := range p.BuildConfigs {
		p.BuildConfigs[index].BuildType = strings.ToLower(p.BuildConfigs[index].BuildType)
		p.BuildConfigs[index].BuildType_Windows = strings.ToLower(p.BuildConfigs[index].BuildType_Windows)
		p.BuildConfigs[index].BuildType_Linux = strings.ToLower(p.BuildConfigs[index].BuildType_Linux)
		p.BuildConfigs[index].BuildType_Darwin = strings.ToLower(p.BuildConfigs[index].BuildType_Darwin)
	}

	// Set matchedConfig as prebuilt config when no config found in toml.
	matchedConfig, err := p.findMatchedConfig(p.ctx.BuildType())
	if err != nil {
		return err
	}
	p.MatchedConfig = matchedConfig
	if p.MatchedConfig == nil {
		// For build_tool packages not supported on current platform, create a nobuild config.
		if p.Package.BuildTool && !p.IsHostSupported() {
			nobuildConfig := buildsystems.BuildConfig{
				BuildSystem: "nobuild",
			}
			p.BuildConfigs = append(p.BuildConfigs, nobuildConfig)
			p.MatchedConfig = &p.BuildConfigs[len(p.BuildConfigs)-1]
		} else {
			return fmt.Errorf("%w for %s", errors.ErrNoMatchedConfigFound, p.NameVersion())
		}
	}
	if p.MatchedConfig.BuildSystem == "prebuilt" && p.MatchedConfig.Url != "" {
		p.Package.Url = p.MatchedConfig.Url
	}
	if p.MatchedConfig.BuildSystem == "prebuilt" && p.MatchedConfig.Checksum != "" {
		p.Package.Checksum = p.MatchedConfig.Checksum
	}

	// Init build config.
	if err := p.initBuildConfig(nameVersion); err != nil {
		return fmt.Errorf("failed to init build config -> %w", err)
	}

	// A pin from `celer install --dag` fixes the source revision of this port for
	// the whole run: it is the revision that was resolved when the DAG was exported.
	// Apply it before validation so a pinned download source does not need an
	// inline checksum in port.toml.
	if pin, ok := pinnedSourceOf(nameVersion); ok {
		p.Package.Checksum = pin
	}

	// Validate port.
	if err := p.validate(); err != nil {
		return fmt.Errorf("failed to validate %s -> %w", p.portFile, err)
	}

	return nil
}

func (p Port) Installed() (bool, error) {
	// Packages like autoconf, m4, automake, libtool cannot be build in windows.
	if !p.IsHostSupported() {
		return true, nil
	}

	// No trace file means not installed.
	if !fileio.PathExists(p.traceFile) {
		return false, nil
	}

	// nobuild is already regard as installed.
	if p.MatchedConfig.BuildSystem == "nobuild" {
		return true, nil
	}

	// Check if meta file exists.
	if !fileio.PathExists(p.metaFile) {
		return false, nil
	}

	// Check if meta data matches.
	metaBytes, err := os.ReadFile(p.metaFile)
	if err != nil {
		return false, err
	}
	targetMeta, err := p.BuildMeta()
	if err != nil {
		// Repo not exist is not error.
		if errors.Is(err, errors.ErrRepoNotExit) {
			return false, nil
		}
		return false, err
	}

	// Remove installed package if build config changed.
	lastMeta := string(metaBytes)
	if lastMeta != targetMeta {
		options := RemoveOptions{
			Purge:      true,
			Recursive:  false,
			BuildCache: true,
		}

		if err := p.Remove(options); err != nil {
			return false, fmt.Errorf("failed to remove installed package -> %w", err)
		}

		// Generate mismatch log file and print into console also.
		p.reportMismatch(p.NameVersion()+" installed meta mismatch",
			"Cached meta differs from this workspace computes:",
			p.meta2hash(lastMeta), p.meta2hash(targetMeta), []byte(lastMeta), []byte(targetMeta))
		return false, nil
	}

	// Verify that all dependencies are also installed.
	// If a dependency was removed the parent's trace/meta still exist but the artifact is gone.
	depsInstalled, err := p.checkDepsInstalled()
	if err != nil {
		return false, fmt.Errorf("failed to check deps installed for %s -> %w", p.NameVersion(), err)
	}

	return depsInstalled, nil
}

// resolveProjectPort returns the port.toml path for (name@version), searching
// in priority order:
//
//  1. <ConfProjectsDir>/<project>/<name>/<version>/port.toml         (project top-level)
//  2. <ConfProjectsDir>/<project>/ports/<name>/<version>/port.toml   (project vendor)
//  3. <PortsDir>/<first-char>/<name>/<version>/port.toml             (global)
//
// Returns the found path, or:
//   - ErrAmbiguousProjectPort if both (1) and (2) exist
//   - ErrPortNotFound if none of the three exists
func (p Port) resolveProjectPort(project, name, version string) (string, error) {
	topLevelPort := filepath.Join(dirs.GetProjectDir(project), name, version, "port.toml")
	vendorPort := filepath.Join(dirs.GetProjectDir(project), "ports", name, version, "port.toml")

	hasTopLevelPort := fileio.PathExists(topLevelPort)
	hasVendorPort := fileio.PathExists(vendorPort)

	switch {
	case hasTopLevelPort && hasVendorPort:
		return "", fmt.Errorf("%w in booth '%s' and '%s' for '%s' — remove one to disambiguate",
			errors.ErrAmbiguousPortFound, project+"/", project+"/"+"ports/", name+"@"+version)

	case hasTopLevelPort:
		return topLevelPort, nil

	case hasVendorPort:
		return vendorPort, nil
	}

	// Fall back to the global ports/ collection.
	publicPort := dirs.GetPortPath(name, version)
	if fileio.PathExists(publicPort) {
		return publicPort, nil
	}

	return "", errors.ErrPortNotFound
}

func (p Port) checkDepsInstalled() (bool, error) {
	for _, nameVersion := range p.MatchedConfig.Dependencies {
		var port = Port{
			DevDep:  p.DevDep,
			HostDep: p.HostDep,
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return false, err
		}
		if installed, _ := port.Installed(); !installed {
			return false, nil
		}
	}
	for _, nameVersion := range p.MatchedConfig.DevDependencies {
		if (p.DevDep || p.HostDep) && p.NameVersion() == nameVersion {
			continue
		}

		var port = Port{
			DevDep:  true,
			HostDep: p.HostDep,
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return false, err
		}
		if installed, _ := port.Installed(); !installed {
			return false, nil
		}
	}

	return true, nil
}

func (p Port) Write(portPath string) error {
	p.Package.Url = ""
	p.Name = ""
	p.Package.Ref = ""
	p.Package.Checksum = ""
	p.Package.SrcDir = ""
	p.BuildConfigs = []buildsystems.BuildConfig{}
	p.BuildConfigs = append(p.BuildConfigs, buildsystems.BuildConfig{
		SystemName:      "",
		SystemNames:     []string{},
		SystemProcessor: "",
		BuildSystem:     "",
		BuildTools:      []string{},
		CStandard:       "",
		CXXStandard:     "",
		Envs:            []string{},
		Patches:         []string{},
		AutogenOptions:  []string{},
		Options:         []string{},
		Dependencies:    []string{},
		DevDependencies: []string{},
		PreConfigure:    []string{},
		PostConfigure:   []string{},
		PreBuild:        []string{},
		PostBuild:       []string{},
		PreInstall:      []string{},
		PostInstall:     []string{},
		DisableDevCache: false,
	})
	bytes, err := toml.Marshal(p)
	if err != nil {
		return err
	}

	// Check if tool exists.
	if fileio.PathExists(portPath) {
		return fmt.Errorf("the port %q is already exists", logger.WorkspaceRelPath(portPath))
	}

	// Make sure the parent directory exists.
	parentDir := filepath.Dir(portPath)
	if err := os.MkdirAll(parentDir, os.ModePerm); err != nil {
		return err
	}
	return os.WriteFile(portPath, bytes, os.ModePerm)
}

func (p *Port) findMatchedConfig(buildType string) (*buildsystems.BuildConfig, error) {
	matchedIndexes := make([]int, 0, len(p.BuildConfigs))

	for index, config := range p.BuildConfigs {
		if p.matchBuildConfig(config) {
			matchedIndexes = append(matchedIndexes, index)
		}
	}

	if len(matchedIndexes) == 0 {
		return nil, nil
	}
	if len(matchedIndexes) > 1 {
		return nil, fmt.Errorf(
			"port %s has %d build_configs matching current platform (%s/%s), please keep only one",
			p.NameVersion(),
			len(matchedIndexes),
			p.currentSystemName(),
			p.currentSystemProcessor(),
		)
	}

	index := matchedIndexes[0]

	// If build type is not specified in port.toml, then set it to the build type defined in celer.toml.
	if p.BuildConfigs[index].BuildType == "" {
		p.BuildConfigs[index].BuildType = buildType
	}

	return &p.BuildConfigs[index], nil
}

// registerExprVars registers the port's common fixed variables into p.exprVars
// and syncs them into the given build config.
func (p *Port) registerExprVars(config *buildsystems.BuildConfig) {
	p.exprVars.Merge(*p.ctx.ExprVars())

	p.exprVars.Put("REPO_DIR", config.PortConfig.RepoDir)
	p.exprVars.Put("SRC_DIR", config.PortConfig.SrcDir)
	p.exprVars.Put("BUILD_DIR", config.PortConfig.BuildDir)
	p.exprVars.Put("PACKAGE_DIR", config.PortConfig.PackageDir)
	p.exprVars.Put("CMAKE_TOOLCHAIN_FILE", filepath.Join(dirs.WorkspaceDir, "toolchain_file.cmake"))
	p.exprVars.Put("PORT_DIR", filepath.Dir(p.portFile))

	// Sync exprVars from port to its buildConfig.
	config.ExprVars = p.exprVars
}

func (p Port) PackageFiles(packageDir, platformName, projectName string) ([]string, error) {
	if !fileio.PathExists(packageDir) {
		return nil, nil
	}

	var files []string
	if err := filepath.WalkDir(packageDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		relativePath, err := filepath.Rel(packageDir, path)
		if err != nil {
			return err
		}

		if p.DevDep || p.HostDep {
			file := filepath.Join(p.ctx.Platform().GetHostName()+"-dev", relativePath)
			files = append(files, file)
		} else {
			libraryDir := filepath.Join(platformName, projectName, p.ctx.BuildType())
			file := filepath.Join(libraryDir, relativePath)
			files = append(files, file)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return files, nil
}

// isProjectPort reports whether this port is defined in project's ports.
func (p Port) isProjectPort() bool {
	return slices.Contains(p.ctx.Project().GetPorts(), p.NameVersion())
}

func (p Port) filterRuntimeFiles(files []string) []string {
	// Only third-party ports drop their executables: dev/host tools and venv
	// packages need theirs, and project ports are the deliverables themselves.
	if p.DevDep || p.HostDep || p.installIntoVenv() || p.isProjectPort() {
		return files
	}

	// Executables under bin/ and sbin/ of non-project ports are filtered and skipped.
	libraryDir := p.ctx.LibraryFolder()
	filtered := make([]string, 0, len(files))
	for _, file := range files {
		relativePath, err := filepath.Rel(libraryDir, file)
		if err != nil {
			filtered = append(filtered, file)
			continue
		}
		first, _, _ := strings.Cut(filepath.ToSlash(relativePath), "/")
		if first == "bin" || first == "sbin" {
			continue
		}
		filtered = append(filtered, file)
	}
	return filtered
}

func (p Port) IsHostSupported() bool {
	// Only build_tool ports (like m4, automake, libtool, autoconf) are restricted to Linux/Darwin.
	if !p.Package.BuildTool {
		return true
	}

	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		return true
	}

	// A build_tool port that declares a matching host build config can still be built natively.
	return p.MatchedConfig != nil && p.MatchedConfig.BuildSystem != "nobuild"
}

func (p Port) validate() error {
	// An empty url means a virtual port, so it is allowed here.
	if p.Name == "" {
		return fmt.Errorf("name of %s is empty", p.Name)
	}

	if p.Package.Ref == "" {
		return fmt.Errorf("version of %s is empty", p.Name)
	}

	// Download links (everything except git repositories, virtual ports and local
	// file paths) must carry a checksum, otherwise the archive cannot be verified
	// or pinned. Local file:/// sources are trusted the same way toolchains are.
	if p.Package.Url != "" &&
		!strings.HasPrefix(p.Package.Url, "file:///") &&
		!strings.HasSuffix(p.Package.Url, ".git") &&
		strings.TrimSpace(p.Package.Checksum) == "" {
		return fmt.Errorf("missing checksum for %s: add a sha-256 checksum to [package] or the matched [build_config]", p.NameVersion())
	}

	for _, config := range p.BuildConfigs {
		if err := config.Validate(); err != nil {
			return err
		}
	}

	return nil
}

func (p Port) matchBuildConfig(config buildsystems.BuildConfig) bool {
	// Merge SystemNames and SystemName into a single list.
	var targetSystemNames []string
	if len(config.SystemNames) > 0 {
		targetSystemNames = config.SystemNames
	} else if config.SystemName != "" {
		targetSystemNames = []string{config.SystemName}
	}

	// Trim whitespace from system names and processor.
	targetSystemProcessor := strings.ToLower(strings.TrimSpace(config.SystemProcessor))
	currentSystemName := strings.ToLower(p.currentSystemName())
	currentProcessor := strings.ToLower(p.currentSystemProcessor())

	// Compare system processor if specified.
	if targetSystemProcessor != "" && targetSystemProcessor != currentProcessor {
		return false
	}

	// Filter by toolchain name if specified.
	if config.ToolchainName != "" {
		currentToolchain := strings.TrimSpace(p.ctx.Platform().GetToolchain().GetName())
		if !strings.EqualFold(strings.TrimSpace(config.ToolchainName), currentToolchain) {
			return false
		}
	}

	// Filter by toolchain version if specified: the port declares the minimum
	// required toolchain version. Only the major.minor part is compared, the
	// patch segment is ignored (e.g. "9.5" requires a toolchain that is 9.5
	// or newer, so 9.5.0 and 11.5.0 match while 9.4.9 does not).
	if config.ToolchainVersion != "" {
		currentToolchainVersion := strings.TrimSpace(p.ctx.Platform().GetToolchain().GetVersion())
		targetToolchainVersion := strings.TrimSpace(config.ToolchainVersion)
		currentMinorVersion := expr.GetMinorVersion(currentToolchainVersion)
		targetMinorVersion := expr.GetMinorVersion(targetToolchainVersion)
		if expr.CompareVersion(currentMinorVersion, targetMinorVersion) < 0 {
			return false
		}
	}

	// system_name_except takes priority: match all systems except this one.
	if config.SystemNameExcept != "" {
		exceptName := strings.ToLower(strings.TrimSpace(config.SystemNameExcept))
		if exceptName == currentSystemName {
			return false
		}
	} else if len(targetSystemNames) > 0 {
		// Make sure one system name can match current system name.
		systemNameMatches := false
		for _, targetSystemName := range targetSystemNames {
			targetSystemName = strings.ToLower(strings.TrimSpace(targetSystemName))
			if targetSystemName != "" && targetSystemName == currentSystemName {
				systemNameMatches = true
			}
		}
		if !systemNameMatches {
			return false
		}
	}

	// Filter by C++ standard: the port declares the minimum C++ standard it
	// needs. If the current toolchain is configured with an older standard, the
	// build_config cannot satisfy the port and must not be selected.
	if required := strings.TrimSpace(config.CXXStandard); required != "" {
		if toolchain := p.ctx.Platform().GetToolchain(); toolchain != nil {
			if current := strings.TrimSpace(toolchain.GetCXXStandard()); current != "" {
				requiredRank := slices.Index(buildsystems.CXXStandards, required)
				currentRank := slices.Index(buildsystems.CXXStandards, current)
				if requiredRank >= 0 && currentRank >= 0 && currentRank < requiredRank {
					return false
				}
			}
		}
	}

	// Filter by C standard: the port declares the minimum C standard it needs.
	// If the current toolchain is configured with an older standard, the
	// build_config cannot satisfy the port and must not be selected.
	if required := strings.TrimSpace(config.CStandard); required != "" {
		if toolchain := p.ctx.Platform().GetToolchain(); toolchain != nil {
			if current := strings.TrimSpace(toolchain.GetCStandard()); current != "" {
				requiredRank := slices.Index(buildsystems.CStandards, required)
				currentRank := slices.Index(buildsystems.CStandards, current)
				if requiredRank >= 0 && currentRank >= 0 && currentRank < requiredRank {
					return false
				}
			}
		}
	}

	// In prebuilt Windows packages, release and debug libraries generally cannot be mixed,
	// if build_type is specified, we must compare it with current build_type from celer.toml.
	if config.BuildType != "" && !strings.EqualFold(config.BuildType, p.ctx.BuildType()) {
		return false
	}

	return true
}

func (p Port) currentSystemName() string {
	if p.DevDep || p.HostDep {
		// Host-side tools/dev dependencies must match the native machine,
		// not the target toolchain. Otherwise ports like ICU may select the
		// target config (for example aarch64) while building an x86_64 host tool.
		hostName := strings.TrimSpace(p.ctx.Platform().GetHostName())
		if _, systemName, ok := strings.Cut(hostName, "-"); ok && systemName != "" {
			return systemName
		}
		return runtime.GOOS
	}

	toolchain := p.ctx.Platform().GetToolchain()
	if toolchain != nil && strings.TrimSpace(toolchain.GetSystemName()) != "" {
		return toolchain.GetSystemName()
	}
	return runtime.GOOS
}

func (p Port) currentSystemProcessor() string {
	if p.DevDep || p.HostDep {
		// Host-side tools/dev dependencies must use the host architecture for
		// build_config matching so we pick the native x86_64 config instead of
		// the target architecture's config.
		hostName := strings.TrimSpace(p.ctx.Platform().GetHostName())
		if systemProcessor, _, ok := strings.Cut(hostName, "-"); ok && systemProcessor != "" {
			return systemProcessor
		}

		switch runtime.GOARCH {
		case "amd64":
			return "x86_64"
		case "arm64":
			return "aarch64"
		default:
			return runtime.GOARCH
		}
	}

	toolchain := p.ctx.Platform().GetToolchain()
	if toolchain != nil && strings.TrimSpace(toolchain.GetSystemProcessor()) != "" {
		return toolchain.GetSystemProcessor()
	}
	return runtime.GOARCH
}

func (p Port) deployExcludes() []string {
	if p.isProjectPort() {
		return nil
	}

	return []string{"/bin/", "/sbin/"}
}
