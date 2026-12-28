package configs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/celer-pkg/celer/buildtools"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/logger"
	"github.com/celer-pkg/celer/internal/pc"
	"github.com/celer-pkg/celer/pkgcache"
	"golang.org/x/sync/errgroup"
)

type InstallPrefer string

const (
	PreferSource   InstallPrefer = "source"
	PreferPackage  InstallPrefer = "package"
	PreferPkgCache InstallPrefer = "pkgcache"
	PreferDevCache InstallPrefer = "devcache"
)

func ParseInstallPrefer(name string) (InstallPrefer, error) {
	prefer := InstallPrefer(strings.ToLower(strings.TrimSpace(name)))
	switch prefer {
	case "", PreferSource, PreferPackage, PreferPkgCache, PreferDevCache:
		return prefer, nil
	default:
		return "", fmt.Errorf("unsupported prefer '%q', expected 'source', 'package', 'pkgcache' or 'devcache'", name)
	}
}

// Install install a port and tell me where it was installed from.
func (p *Port) Install(options InstallOptions) (fromWhere string, retErr error) {
	// Top-level install owns one staging dir for the whole dependency tree.
	// Nested installs reuse options.StagingDir so deps aggregate in one place.
	if p.Parent == "" {
		p.installReport = newInstallReport(p.NameVersion())

		// Before configuration, all depdendencies/dev_dependencies files
		// would be gathered into this folder.
		stagingDir, err := dirs.NewTmpStagingDir(p.NameVersion())
		if err != nil {
			return "", err
		}
		options.StagingDir = stagingDir

		// The top-level owner remove it on every return path if no error.
		defer func() {
			if retErr == nil && p.installReport != nil {
				// Retry because build tools (e.g. Bazel) may release file handles a moment after they exit.
				if err := fileio.RemoveWithRetry(stagingDir); err != nil {
					logger.PrintWarning("Failed to remove staging dir '%s' -> %s.", stagingDir, err)
				}
			}
		}()
	}
	p.bindStagingDir(options.StagingDir)

	defer func() {
		if retErr != nil || p.installReport == nil {
			return
		}

		// An empty fromWhere signals a strict "Prefer" miss (the port was not
		// installed from the requested path), so there is nothing to report.
		if fromWhere == "" {
			return
		}
		p.installReport.add(p, fromWhere)

		// Only top-level port writes report files.
		if p.Parent == "" {
			reportPath, err := p.installReport.write(p)
			if err != nil {
				logger.PrintWarning("Failed to write install report for %s -> %s.", p.NameVersion(), err)
				return
			}

			logger.PrintPass("%s's install report is generated", p.NameVersion())
			logger.PrintHint("Location: %s", reportPath)
		}
	}()

	// There is no need to read p.Installed() if build with --force, this API may time-consuming.
	var installed bool
	if options.Force {
		installed = false
	} else {
		if result, err := p.Installed(); err != nil {
			return "", err
		} else {
			installed = result
		}
	}

	// Remvoe installed port when repo source changed.
	if p.sourceModified {
		options := RemoveOptions{
			Purge:      true,
			Recursive:  false,
			BuildCache: false,
		}
		if err := p.Remove(options); err != nil {
			return "", fmt.Errorf("failed to remove installed package '%s' -> %w", p.NameVersion(), err)
		}
		installed = false // Mark as not installed.
	}

	// If preinstalled and not with "--force/-f", report and return.
	if installed && !options.Force {
		if p.IsHostSupported() {
			logger.PrintPass("package: %s", p.NameVersion())
			if p.Package.NoInstall {
				logger.PrintHint("No files installed (no_install is enabled)")
			} else {
				installedDir := expr.If(p.DevDep || p.HostDep,
					filepath.Join(dirs.InstalledDir, p.ctx.Platform().GetHostName()+"-dev"),
					filepath.Join(dirs.InstalledDir,
						p.ctx.Platform().GetName()+"@"+p.ctx.Project().GetName()+"@"+p.ctx.BuildType()),
				)
				logger.PrintHint("Location: %s", installedDir)
			}
		}
		return "preinstalled", nil
	}

	// Check if cpython version conflicts with venv version defined in celer.toml.
	// Skip this check when the top-level port is cpython itself.
	if p.Parent == "" && p.Name != "cpython" {
		if err := p.checkCPythonVersionConflict(); err != nil {
			return "", err
		}
	}

	// Force clear conditions:
	// 1. root port with --force
	// 2. children port with --force and -recursive
	forceClear := options.Force && (p.Parent == "" || (p.Parent != "" && options.Recursive))

	// Remove build cache and logs when forcing install. The source repo is only
	// reset on explicit request (--clean-source), so uncommitted local changes
	// are never discarded silently.
	if forceClear {
		// Remove installed port with its build cache, logs.
		if err := p.Remove(RemoveOptions{
			Purge:      true,
			BuildCache: true,
			Recursive:  options.Recursive,
		}); err != nil {
			return "", fmt.Errorf("failed to remove installed package -> %w", err)
		}

		if options.CleanSource {
			if err := p.MatchedConfig.Clean(); err != nil {
				return "", fmt.Errorf("failed to clean source repo -> %w", err)
			}
		} else if p.sourceRepoModified() {
			logger.PrintWarning("%s's source repo has uncommitted changes, they are kept. "+
				"Pass --clean-source to reset the repo.", p.NameVersion())
		}
	}

	// Fresh bookkeeping for this install. Paths that can build from source prepare
	// all sources, tools and metadata up front, before any compilation starts.
	if p.Parent == "" {
		visitedPorts = map[string]bool{}
		clonedPorts = map[string]bool{}
	}

	if p.Parent == "" && !options.SourcesPrepared && p.mayBuildFromSource(options.Prefer) {
		if err := preparePorts([]*Port{p}); err != nil {
			return "", err
		}
		options.SourcesPrepared = true
	}

	// Install from source for non-buildconfig case and prebuild case.
	if options.Prefer == "" && (len(p.BuildConfigs) == 0 ||
		(p.MatchedConfig.BuildSystem == "prebuilt" && p.MatchedConfig.Url != "")) {
		if err := p.installFromSource(options); err != nil {
			return "", err
		}
		if len(p.BuildConfigs) == 0 {
			return "nobuild", nil
		}

		return "prebuilt", nil
	}

	// Strict single-path installs: for every Prefer value except empty,
	// only the requested path is attempted. If that path is unavailable the
	// port is left uninstalled and fromWhere stays empty.
	switch options.Prefer {
	case PreferSource:
		if err := p.installFromSource(options); err != nil {
			return "", err
		}
		return "source", nil

	case PreferPackage:
		if installed, err := p.installFromPackage(options); err != nil {
			return "", err
		} else if installed {
			return "package", nil
		}
		return "", nil

	case PreferPkgCache:
		// Prebuilt packages are restored from their url/archive instead
		// of restore from pkgcache.
		if p.MatchedConfig.BuildSystem == "prebuilt" {
			if err := p.installFromSource(options); err != nil {
				return "", err
			}
			return "prebuilt", nil
		}
		if forceClear || p.shouldSkipArtifactPkgCache() {
			return "", nil
		}
		if installed, err := p.installFromPkgCache(options); err != nil {
			return "", err
		} else if installed {
			return "pkgcache", nil
		}
		return "", nil

	case PreferDevCache:
		if installed, err := p.installFromDevCache(options); err != nil {
			return "", err
		} else if installed {
			return "devcache", nil
		}
		return "", nil

	case "":
		// The default chain below.

	default:
		return "", fmt.Errorf("unsupported prefer path %q, expected source, package, pkgcache or devcache", options.Prefer)
	}

	// Default ordered fallback (package -> pkgcache -> devcache -> source).
	// 1. Try to install from package.
	if installed, err := p.installFromPackage(options); err != nil {
		return "", err
	} else if installed {
		return "package", nil
	}

	// 2. Try to install from artifact package cache for target packages only.
	if !forceClear && !p.shouldSkipArtifactPkgCache() {
		if installed, err := p.installFromPkgCache(options); err != nil {
			return "", err
		} else if installed {
			return "pkgcache", nil
		}
	}

	// 3. Try to install from local dev cache for hostDep/devDep.
	if installed, err := p.installFromDevCache(options); err != nil {
		return "", err
	} else if installed {
		return "devcache", nil
	}

	// 4. Fallback: install from source.
	if err := p.installFromSource(options); err != nil {
		return "", err
	}

	return "source", nil
}

// hasPackageOutput reports whether the build produced files besides the meta
// file. An empty package must not be published to the artifact cache.
func (p Port) hasPackageOutput() bool {
	found := false
	err := filepath.WalkDir(p.PackageDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.HasSuffix(path, ".meta") {
			return nil
		}
		found = true
		return filepath.SkipAll
	})
	return err == nil && found
}

// shouldSkipArtifactPkgCache reports whether the artifact pkgcache must be
// bypassed for both restore and store. Dev/host builds use the local
// toolchain, which differs per machine; locally modified sources mean the
// developer is iterating and shouldn't see stale cache hits or pollute the
// cache for others.
func (p Port) shouldSkipArtifactPkgCache() bool {
	return p.DevDep || p.HostDep || p.sourceModified
}

// sourceRepoModified reports whether the port's source repo has uncommitted
// changes. Only git-tracked sources can be inspected, so a repo without .git
// (e.g. a prebuilt source not restored from the repo cache) reports false.
func (p *Port) sourceRepoModified() bool {
	repoDir := p.MatchedConfig.PortConfig.RepoDir
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return false
	}

	modified, err := git.IsModified(repoDir)
	if err != nil {
		return false
	}

	return modified
}

// pkgCacheStoreSkipReason returns the reason the artifact pkgcache upload
// should be skipped after a source build. Empty string means upload is OK.
func (p *Port) pkgCacheStoreSkipReason() (string, error) {
	if p.ctx.Offline() {
		return "offline mode", nil
	}

	// Source modifications recorded before celer started building (see
	// installFromSource).
	if p.sourceModified {
		return "source repo is modified", nil
	}

	// Only repos that match the configured source ref can store package cache.
	if strings.HasSuffix(p.MatchedConfig.PortConfig.Url, ".git") {
		repoRef := expr.If(p.Package.Checksum != "", p.Package.Checksum, p.Package.Ref)
		mismatchDetails, err := git.CheckIfRefMatches(p.ctx, p.NameVersion(), p.MatchedConfig.PortConfig.RepoDir, repoRef)
		if err != nil {
			return fmt.Sprintf("cannot verify the source ref '%s' of %s (%v)", repoRef, p.NameVersion(), err), nil
		}
		if mismatchDetails != "" {
			return mismatchDetails, nil
		}
	}
	return "", nil
}

func (p Port) Clone() error {
	// Skip if this port was already cloned in the current cloneAllRepos run.
	key := p.visitedKey()
	if clonedPorts[key] {
		return nil
	}
	clonedPorts[key] = true

	for _, nameVersion := range p.MatchedConfig.DevDependencies {
		var port = Port{
			DevDep: true,
			Parent: p.NameVersion(),
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		// A dev/host dependency is built by every agent for itself: its artifact
		// goes to the local devcache, never to the shared artifact pkgcache, so a
		// pinned checksum cannot spare it the source.
		if err := port.Clone(); err != nil {
			return err
		}
	}

	for _, nameVersion := range p.MatchedConfig.Dependencies {
		var port = Port{
			DevDep:  p.DevDep,
			HostDep: p.DevDep || p.HostDep,
			Parent:  p.NameVersion(),
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		if err := port.Clone(); err != nil {
			return err
		}
	}

	// An empty url means virtual port, no need to clone.
	if p.Package.Url != "" {
		// Repo may archived in pkgcache/repos with filename of commit hash,
		// we prefer clone with commit, so that repo can restore from pkgcache/repos.
		repoRef := expr.If(p.Package.Checksum != "", p.Package.Checksum, p.Package.Ref)
		if err := p.MatchedConfig.Clone(p.Package.Url, repoRef, p.Package.Archive, p.Package.Depth); err != nil {
			return err
		}
	}

	return nil
}

func (p Port) doInstallFromPkgCache(options InstallOptions) (bool, error) {
	// Try to install dependencies first.
	for _, nameVersion := range p.MatchedConfig.Dependencies {
		// Skip Init() for already-processed ports.
		key := visitedKeyOf(nameVersion, p.DevDep, p.HostDep)
		if visitedPorts[key] {
			continue
		}

		var port Port
		port.DevDep = p.DevDep
		port.HostDep = p.HostDep
		port.Parent = p.NameVersion()
		port.installReport = p.installReport

		if err := port.Init(p.ctx, nameVersion); err != nil {
			return false, err
		}

		// A nobuild dependency always has no artifact.
		noBuild := port.MatchedConfig.BuildSystem == "nobuild"
		if fromWhere, err := port.Install(options); err != nil {
			return false, err
		} else if options.Prefer == PreferPkgCache && fromWhere == "" && !noBuild {
			// A dependency that is not in the cache is a hard failure in strict
			// mode: the restored package would be incomplete otherwise.
			// nobuild ports are source-only and legitimately have no artifact.
			return false, fmt.Errorf("dependency %s is not available in pkgcache", nameVersion)
		}
		visitedPorts[key] = true
	}

	// Calculate buildhash.
	buildhash, err := p.BuildHash()
	if err != nil {
		return false, fmt.Errorf("failed to calculate buildhash -> %w", err)
	}

	// Read cache file and extract them to package dir.
	artifactCache := p.ctx.PkgCache().GetArtifactCache()
	if artifactCache != nil {
		restored, err := artifactCache.Restore(p.PackageDir, p.NameVersion(), p.MatchedConfig.BuildSystem, buildhash)
		if err != nil {
			return false, fmt.Errorf("read cache with build hash: %s", err)
		}

		// Explain the reason why an unexpected miss happened.
		if !restored && p.MatchedConfig.BuildSystem != "nobuild" {
			p.explainCacheMiss(artifactCache, buildhash)
		}
		return restored, nil
	}

	return false, nil
}

func (p *Port) installFromPackage(options InstallOptions) (bool, error) {
	// No package no install.
	if !fileio.PathExists(p.MatchedConfig.PortConfig.PackageDir) {
		return false, nil
	}

	// Install dependencies.
	if err := p.installDependencies(options); err != nil {
		return false, err
	}

	// Check if have meta file in package, no meta file means the package is invalid.
	var metaFile string
	entities, err := os.ReadDir(p.MatchedConfig.PortConfig.PackageDir)
	if err != nil {
		return false, fmt.Errorf("failed to read package dir -> %w", err)
	}
	for _, entity := range entities {
		if strings.HasSuffix(entity.Name(), ".meta") {
			metaFile = filepath.Join(p.MatchedConfig.PortConfig.PackageDir, entity.Name())
			break
		}
	}
	if metaFile == "" {
		// A package dir without a meta file is the leftover of a build that was
		// killed. It must not fail every later install: drop it and report a miss so the caller falls through to
		// pkgcache/devcache/source (all of which clean the dir themselves).
		suffix := expr.If(p.DevDep || p.HostDep, "[dev]", "")
		logger.PrintWarning("Removing incomplete package dir %s (no meta file found) for %s.", p.PackageDir, p.NameVersion()+suffix)
		if err := p.Remove(RemoveOptions{Purge: true, BuildCache: true}); err != nil {
			return false, fmt.Errorf("failed to remove incomplete package dir %s -> %w", p.PackageDir, err)
		}
		return false, nil
	}

	// Install from package if meta matches.
	metaBytes, err := os.ReadFile(metaFile)
	if err != nil {
		return false, fmt.Errorf("failed to read package meta of %s -> %w", p.NameVersion(), err)
	}
	newMeta, err := p.BuildMeta()
	if err != nil {
		return false, fmt.Errorf("failed to calculate meta of %s -> %w", p.NameVersion(), err)
	}

	// Remove outdated package.
	localMeta := string(metaBytes)
	if localMeta != newMeta {
		// Remove outdated package and install from source again.
		logger.Printf(logger.Warning, "\n================ The outdated package of %s will be removed now. ================\n", p.NameVersion())
		remoteOptions := RemoveOptions{
			Purge:      true,
			Recursive:  false,
			BuildCache: true,
		}
		if err := p.Remove(remoteOptions); err != nil {
			return false, fmt.Errorf("failed to remove outdated package -> %w", err)
		}

		// The sources may exist by now since deploy prepared them in advance.
		if !options.SourcesPrepared {
			if err := p.prepareSources(); err != nil {
				return false, err
			}
		}
		if err := p.ctx.Platform().Setup(); err != nil {
			return false, err
		}
		if err := p.doInstallFromSource(); err != nil {
			return false, fmt.Errorf("failed to install from source -> %w", err)
		}
	}

	if err := p.doInstallFromPackage(p.InstalledDir); err != nil {
		return false, fmt.Errorf("failed to install from package -> %w", err)
	}

	if err := p.writeTraceFile("package"); err != nil {
		return false, err
	}

	return true, nil
}

func (p *Port) installFromPkgCache(options InstallOptions) (bool, error) {
	// Check if pkgCache has been configured.
	pkgCache := p.ctx.PkgCache()
	if pkgCache == nil || (pkgCache.GetFS() == nil && pkgCache.GetMinio() == nil) {
		return false, nil
	}

	installed, err := p.doInstallFromPkgCache(options)
	if err != nil {
		// Repo not exist is not error.
		if errors.Is(err, errors.ErrRepoNotExit) {
			return false, nil
		}
		return false, err
	}

	if installed {
		// Install dependencies also.
		if err := p.installDependencies(options); err != nil {
			return false, err
		}

		if err := p.doInstallFromPackage(p.InstalledDir); err != nil {
			return false, err
		}

		return true, p.writeTraceFile("pkgcache")
	}

	return false, nil
}

func (p *Port) installFromDevCache(options InstallOptions) (bool, error) {
	// Install from local dev cache only work for hostDev or devDep.
	if !p.HostDep && !p.DevDep {
		return false, nil
	}

	// Rebuild with force.
	if options.Force {
		return false, nil
	}

	// Disable devCache in build_config.
	// For some library like icu, cross-compile it should base on its native build cache dir.
	if p.MatchedConfig.DisableDevCache {
		return false, nil
	}

	// Check if devCache has been configured.
	devCache := p.ctx.DevCache()
	if devCache == nil {
		return false, nil
	}

	installed, err := p.doInstallFromDevCache(options)
	if err != nil {
		// Repo not exist is not error.
		if errors.Is(err, errors.ErrRepoNotExit) {
			return false, nil
		}
		return false, err
	}

	if installed {
		// Install dependencies also.
		if err := p.installDependencies(options); err != nil {
			return false, err
		}

		if err := p.doInstallFromPackage(p.InstalledDir); err != nil {
			return false, err
		}

		fromDir := devCache.GetDir()
		return true, p.writeTraceFile(fmt.Sprintf("dev-cache (%s)", fromDir))
	}

	return false, nil
}

func (p *Port) installFromSource(options InstallOptions) error {
	// The sources may exist by now since deploy prepared them in advance.
	if !options.SourcesPrepared {
		if err := p.prepareSources(); err != nil {
			return err
		}
	}

	// Record the source state before applying patches or builds dependencies.
	p.sourceModified = p.sourceRepoModified()

	// Setup build platform.
	if err := p.ctx.Platform().Setup(); err != nil {
		return err
	}

	// Install all dependencies for current port.
	if err := p.installAllDependencies(options); err != nil {
		return err
	}

	// Prepare dependencies into the staging dir before building it.
	haveDependencies := len(p.MatchedConfig.Dependencies) > 0 || len(p.MatchedConfig.DevDependencies) > 0
	if haveDependencies && (options.Force || !p.MatchedConfig.Configured()) {
		logger.Printf(logger.Title, "\n[prepare dependencies: %s]\n", p.NameVersion())
		if err := p.stagingDepsFiles(map[string]bool{}, options.StagingDir); err != nil {
			return err
		}
	}

	// Firstly, install to package dir.
	if err := p.doInstallFromSource(); err != nil {
		return err
	}

	// - Python packages: copy from PACKAGE_DIR to venv
	// - C++ packages: copy to InstalledDir.
	destDir := p.InstalledDir
	if p.installIntoVenv() {
		if buildtools.PythonTool == nil {
			return fmt.Errorf("python tool is not available for %s", p.NameVersion())
		}
		destDir = buildtools.PythonTool.VenvDir()
	}
	if err := p.doInstallFromPackage(destDir); err != nil {
		return err
	}

	return p.writeTraceFile("source")
}

func (p Port) doInstallFromPackage(destDir string) error {
	return p.installPackageFiles(destDir, false)
}

// doInstallFromPackageWithLinks installs package files into a staging tree.
// Staging trees are temporary and read-only during builds, so hard links avoid
// copying large dependency trees. pkg-config files are copied instead because
// their prefix is rewritten in place.
func (p Port) doInstallFromPackageWithLinks(destDir string) error {
	return p.installPackageFiles(destDir, true)
}

func (p Port) installPackageFiles(destDir string, useLinks bool) error {
	// Some libraries are already present on the board and are exported
	// as ports as a build dependency.
	if p.Package.NoInstall {
		if useLinks {
			return nil
		}
		return p.installPackageMeta()
	}

	// Check and repair current port.
	files, err := p.PackageFiles(
		p.PackageDir,
		p.ctx.Platform().GetName(),
		p.ctx.Project().GetName(),
	)
	if err != nil {
		return err
	}

	// Staging trees (useLinks) are build-time views and keep every file.
	// Only the installed tree need to drop bin/sbin of non-project ports.
	if !useLinks {
		files = p.filterRuntimeFiles(files)
	}

	// Copy files from package to installed dir.
	for _, file := range files {
		if p.DevDep || p.HostDep {
			file = strings.TrimPrefix(file, p.ctx.Platform().GetHostName()+"-dev"+string(os.PathSeparator))
		} else {
			file = strings.TrimPrefix(file, filepath.Join(p.ctx.LibraryFolder(), string(os.PathSeparator)))
		}

		src := filepath.Join(p.PackageDir, file)
		dest := filepath.Join(destDir, file)

		// Rename meta file as new name in meta folder.
		if strings.HasSuffix(file, ".meta") {
			dest = p.metaFile
		}

		// Ensure dest dir exists.
		if err := fileio.MkdirAll(filepath.Dir(dest), os.ModePerm); err != nil {
			return err
		}

		if useLinks && !strings.HasSuffix(file, ".meta") && !strings.HasSuffix(file, ".pc") {
			if err := fileio.LinkOrCopyFile(src, dest); err != nil {
				return fmt.Errorf("failed to link file -> %w", err)
			}
		} else if err := fileio.CopyFile(src, dest); err != nil {
			return fmt.Errorf("failed to copy file -> %w", err)
		}
	}

	return nil
}

// installPackageMeta publishes only the package meta file for no_install ports,
// matching what Installed() expects without copying any package payload.
func (p Port) installPackageMeta() error {
	matches, err := filepath.Glob(filepath.Join(p.PackageDir, "*.meta"))
	if err != nil {
		return err
	}
	if len(matches) == 0 {
		return nil
	}
	if err := fileio.MkdirAll(filepath.Dir(p.metaFile), os.ModePerm); err != nil {
		return err
	}
	if err := fileio.CopyFile(matches[0], p.metaFile); err != nil {
		return fmt.Errorf("failed to copy meta file -> %w", err)
	}
	return nil
}

func (p *Port) doInstallFromDevCache(options InstallOptions) (bool, error) {
	// Try to install dependencies first.
	for _, nameVersion := range p.MatchedConfig.Dependencies {
		// Skip Init() for already-processed ports.
		key := visitedKeyOf(nameVersion, p.DevDep, p.HostDep)
		if visitedPorts[key] {
			continue
		}

		var port Port
		port.DevDep = p.DevDep
		port.HostDep = p.HostDep
		port.Parent = p.NameVersion()
		port.installReport = p.installReport
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return false, err
		}

		if _, err := port.Install(options); err != nil {
			return false, err
		}
		visitedPorts[key] = true
	}

	// No repo means cannot computer meta.
	if !fileio.PathExists(p.MatchedConfig.PortConfig.RepoDir) {
		return false, nil
	}

	// Calculate buildhash.
	// For dev deps the build meta contains the workspace
	// dir (see GenPlatformTomlString), so the hash is workspace-specific.
	buildhash, err := p.BuildHash()
	if err != nil {
		return false, fmt.Errorf("failed to calculate build hash -> %w", err)
	}

	// Read cache file and extract them to package dir.
	devArtifactCache := p.ctx.DevCache().GetDevArtifactCache()
	restored, err := devArtifactCache.Restore(p.PackageDir, p.NameVersion(), buildhash)
	if err != nil {
		return false, fmt.Errorf("failed to read cache with build hash -> %w", err)
	}

	return restored, nil
}

func (p *Port) doInstallFromSource() error {
	var installFailed bool
	defer func() {
		// Remove package dir if install failed.
		if installFailed {
			if err := os.RemoveAll(p.PackageDir); err != nil {
				fmt.Printf("remove broken package dir %s: %s\n", p.PackageDir, err)
			}
		}
	}()

	// Clean package directory.
	if err := os.RemoveAll(p.PackageDir); err != nil {
		installFailed = true
		return fmt.Errorf("failed to clean package dir %s -> %w", p.PackageDir, err)
	}

	// Check if need to store pkgcache and remember the skip reason.
	skipReason, err := p.pkgCacheStoreSkipReason()
	if err != nil {
		return err
	}
	p.pkgCacheStoreSkippedReason = skipReason

	// Call matched buildsystem to configure, build and install.
	if err := p.MatchedConfig.Install(p.Package.Url, p.Package.Ref, p.Package.Archive); err != nil {
		installFailed = true
		return err
	}

	// Generate meta file and store cache.
	buildSystem := p.MatchedConfig.BuildSystem
	if buildSystem != "nobuild" {
		// Write meta file with installed files and build environment.
		metaData, err := p.BuildMeta()
		if err != nil {
			installFailed = true
			return err
		}
		metaFile := filepath.Join(p.PackageDir, p.meta2hash(metaData)) + ".meta"
		if err := fileio.MkdirAll(filepath.Dir(metaFile), os.ModePerm); err != nil {
			installFailed = true
			return err
		}
		if err := os.WriteFile(metaFile, []byte(metaData), os.ModePerm); err != nil {
			installFailed = true
			return err
		}

		// Non-pip virtual ports may have no build output. Pip ports are
		// cacheable even they have no local source tree.
		repoExists := fileio.IsNotEmpty(p.MatchedConfig.PortConfig.RepoDir)
		if p.Package.Url == "" && (p.MatchedConfig.BuildSystem != "pip" || repoExists) {
			return nil
		}

		// Store package cache with meta file inside. `readonly` only applies to
		// storing: restoring an artifact stays allowed either way.
		if err := p.tryStoreArtifact(metaData); err != nil {
			return err
		}

		// Store hostDep/devDep into local dir to speed up re-building them
		// after the workspace's buildtrees is cleaned.
		if p.HostDep || p.DevDep {
			devArtifactCache := p.ctx.DevCache().GetDevArtifactCache()
			if err := devArtifactCache.Store(p.PackageDir, metaData); err != nil {
				return err
			}
		}
	}

	return nil
}

// mayBuildFromSource reports whether the chosen install path can enter a source
// build (directly or through an outdated package fallback).
func (p *Port) mayBuildFromSource(prefer InstallPrefer) bool {
	switch prefer {
	case PreferSource, PreferPackage, "":
		return true
	case PreferPkgCache:
		return p.MatchedConfig != nil && p.MatchedConfig.BuildSystem == "prebuilt"
	default:
		return false
	}
}

// prepareSources prepares this port's dependency tree, used by fallback paths
// when the top-level install did not prepare it in advance.
func (p *Port) prepareSources() error {
	return preparePorts([]*Port{p})
}

func (p *Port) tryStoreArtifact(metaData string) error {
	// For prebuilt, its artifact is binary files,
	// artifacts for different arch can not co-exist in artifact cache,
	// so we ignore storing artifact for 'prebuilt'.
	if p.MatchedConfig.BuildSystem == "prebuilt" {
		return nil
	}

	// No package output, no store.
	if !p.hasPackageOutput() {
		return nil
	}

	// pkgcache no configure, no store.
	pkgCache := p.ctx.PkgCache()
	if pkgCache == nil {
		logger.PrintWarning("Storing the artifact was aborted because pkgcache is not configured.")
		return nil
	}

	// pkgcache readonly, no store.
	if pkgCache.IsReadOnly() {
		logger.PrintWarning("Storing the artifact was aborted because pkgcache is configured as readonly.")
		return nil
	}

	// One of FS and minio should be configured.
	if pkgCache.GetFS() == nil && pkgCache.GetMinio() == nil {
		logger.PrintWarning("Storing the artifact was aborted because neither 'fs' nor 'minio' is configured for pkgcache.")
		return nil
	}

	// The reason to skip store may be "source is modified" and others.
	if p.pkgCacheStoreSkippedReason != "" {
		logger.PrintWarning("Storing the artifact was aborted because %s.", p.pkgCacheStoreSkippedReason)
		return nil
	}

	// Dev/host port should be skipped.
	if p.shouldSkipArtifactPkgCache() {
		return nil
	}

	// Check if artifact cache configured.
	artifactCache := pkgCache.GetArtifactCache()
	if artifactCache == nil {
		return nil
	}
	if err := artifactCache.Store(p.MatchedConfig.PortConfig.PackageDir, metaData); err != nil {
		return err
	}

	// Best-effort prune. It is opt-in: keep_artifact_count is unset by default, so a node
	// without the setting never deletes artifacts that other nodes share the same cache with.
	// Pruning keeps only the newest artifacts of this port, ordered by the git commit
	// time recorded in each artifact's meta; archive sources record the archive checksum
	// instead of a commit, so no resolver is passed and they are ordered by storage time.
	if keepCount := pkgCache.GetKeepArtifactCount(); keepCount > 0 {
		var commitTime pkgcache.CommitTime
		repoDir := p.MatchedConfig.PortConfig.RepoDir
		if repoDir != "" && strings.HasSuffix(p.Package.Url, ".git") {
			commitTime = func(ref string) (int64, bool) {
				unixTime, err := git.CommitTime(repoDir, ref)
				if err != nil {
					return 0, false
				}
				return unixTime, true
			}
		}
		if err := artifactCache.Prune(p.NameVersion(), keepCount, commitTime); err != nil {
			logger.PrintWarning("Failed to prune expired artifacts of %s -> %s.", p.NameVersion(), err)
		}
	}

	return nil
}

func (p *Port) checkAllTools() error {
	var allTools []string
	pythonRequired := p.MatchedConfig.PythonEnvRequired()
	seen := map[string]bool{}

	// collect walks the whole dependency tree and gathers every port's build
	// tools, so all build tools are prepared up front instead of one-by-one
	// while dependencies are compiled.
	var collect func(port Port) error
	collect = func(port Port) error {
		key := port.visitedKey()
		if seen[key] {
			return nil
		}
		seen[key] = true

		for _, nameVersion := range port.MatchedConfig.DevDependencies {
			var dep = Port{
				DevDep: true,
				Parent: port.NameVersion(),
			}
			if err := dep.Init(p.ctx, nameVersion); err != nil {
				return err
			}
			pythonRequired = pythonRequired || dep.MatchedConfig.PythonEnvRequired()
			allTools = append(allTools, dep.MatchedConfig.CheckTools()...)
			if err := collect(dep); err != nil {
				return err
			}
		}

		for _, nameVersion := range port.MatchedConfig.Dependencies {
			var dep = Port{
				DevDep:  port.DevDep,
				HostDep: port.DevDep || port.HostDep,
				Parent:  port.NameVersion(),
			}
			if err := dep.Init(p.ctx, nameVersion); err != nil {
				return err
			}
			pythonRequired = pythonRequired || dep.MatchedConfig.PythonEnvRequired()
			allTools = append(allTools, dep.MatchedConfig.CheckTools()...)
			if err := collect(dep); err != nil {
				return err
			}
		}

		return nil
	}

	// The top-level port's own tools plus every transitive dependency's tools.
	allTools = append(allTools, p.MatchedConfig.CheckTools()...)
	if err := collect(*p); err != nil {
		return err
	}

	// Add 'ccache' if enabled.
	if p.ctx.CCacheEnabled() {
		allTools = append(allTools, "ccache")
	}

	// Validate tools exist and ensure tool paths are in PATH.
	if err := buildtools.CheckToolsWithPython(p.ctx, pythonRequired, allTools...); err != nil {
		return err
	}

	// Refresh dynamic expression variables after tool detection because some
	// ports rely on build_tools-provided paths during option expansion.
	if exprVars := p.ctx.ExprVars(); exprVars != nil {
		if buildtools.PythonTool != nil {
			buildtools.PythonTool.RegisterExprVars(exprVars)
		}
	}

	// Refresh the port's expr vars from the context, so that variables
	// registered during tool detection above are visible to the
	// top-level port's option expansion.
	p.registerExprVars(p.MatchedConfig)
	return nil
}

// collectAllDeps walks the full transitive dependency tree (deps +
// dev_deps) starting from p, returning a de-duplicated list of every
// name@version reachable — excluding p itself.
func (p *Port) collectAllDeps() ([]string, error) {
	seenMap := map[string]bool{}

	var collect func(nameVersion string) error
	collect = func(nameVersion string) error {
		// Collect if not seen before.
		if seenMap[nameVersion] {
			return nil
		}
		seenMap[nameVersion] = true

		// Collect deps and dev_deps.
		var port Port
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return fmt.Errorf("failed to init %s -> %w", nameVersion, err)
		}
		for _, dep := range port.MatchedConfig.Dependencies {
			if err := collect(dep); err != nil {
				return err
			}
		}
		for _, dep := range port.MatchedConfig.DevDependencies {
			if err := collect(dep); err != nil {
				return err
			}
		}

		return nil
	}

	// Walk from p's direct deps (p itself is the root port, already inited).
	if p.MatchedConfig != nil {
		for _, dep := range p.MatchedConfig.Dependencies {
			if err := collect(dep); err != nil {
				return nil, err
			}
		}
		for _, dep := range p.MatchedConfig.DevDependencies {
			if err := collect(dep); err != nil {
				return nil, err
			}
		}
	}

	// Return converted slice from map.
	var result []string
	for item := range seenMap {
		result = append(result, item)
	}
	return result, nil
}

// preWarmMetaCache computes GenPortTomlString, GetBuildConfig, and
// CheckHostSupported for all transitive dependencies in parallel, filling the
// sync.Map caches before the serial install pipeline begins.
//
// Must be called AFTER cloneAllRepos (so repos are cloned and GetCommitHash
// won't hit ErrRepoNotExit) and AFTER checkAllTools (so exprVars is final and
// Port.Init's ExprVars().Clone() has no writer race).
func (p *Port) preWarmMetaCache() error {
	nameVersions, err := p.collectAllDeps()
	if err != nil {
		return err
	}
	if len(nameVersions) == 0 {
		return nil
	}

	// Meta pre-warm is IO-bound (read port.toml + git log), not CPU-bound like compilation.
	jobs := p.ctx.Jobs() * 10
	if jobs <= 0 {
		jobs = 4
	}

	var group errgroup.Group
	group.SetLimit(jobs)

	for _, item := range nameVersions {
		nameVersion := item
		group.Go(func() error {
			// ErrRepoNotExit is expected for ports with a checksum: they are
			// skipped by cloneAllRepos (they will be restored from pkgcache instead),
			// so their repo dir doesn't exist and GetCommitHash returns this error,
			// It's not a real failure.
			if _, err := p.GenPortTomlString(nameVersion, false); err != nil {
				if !errors.Is(err, errors.ErrRepoNotExit) {
					return fmt.Errorf("failed to generate port toml string for %s as target -> %w", nameVersion, err)
				}
			}

			// Some ports can only be built for the cross-compile toolchain (e.g. system_processor = "aarch64"),
			// so init them as devDep matches no host build config, then CheckHostSupported returns false for
			// them and there is nothing to pre-warm on the dev/host side, just skip prewarm for them.
			if p.CheckHostSupported(nameVersion) {
				if _, err := p.GenPortTomlString(nameVersion, true); err != nil {
					if !errors.Is(err, errors.ErrRepoNotExit) {
						return fmt.Errorf("failed to generate port toml string for %s as dev/host -> %w", nameVersion, err)
					}
				}

				if _, err := p.GetBuildConfig(nameVersion, true); err != nil {
					return fmt.Errorf("cannot find matched build config for %s as dev/host -> %w", nameVersion, err)
				}
			}

			// Pre-warm buildConfigCache.
			if _, err := p.GetBuildConfig(nameVersion, false); err != nil {
				return fmt.Errorf("cannot find matched build_config for %s as target -> %w", nameVersion, err)
			}

			// Pre-warm hostSupportedCache.
			p.CheckHostSupported(nameVersion)
			return nil
		})
	}

	return group.Wait()
}

func (p Port) installAllDependencies(options InstallOptions) error {
	if err := p.installDevDependencies(options); err != nil {
		return err
	}
	if err := p.installDependencies(options); err != nil {
		return err
	}
	return nil
}

func (p Port) installDependencies(options InstallOptions) error {
	for _, nameVersion := range p.MatchedConfig.Dependencies {
		name, _, _ := strings.Cut(nameVersion, "@")
		if name == p.Name {
			return fmt.Errorf("%s's dependencies contains circular dependency: %s", p.NameVersion(), name)
		}

		// Compute key early to skip Init() for already-processed ports.
		key := visitedKeyOf(nameVersion, p.DevDep, false)
		if _, alreadyProcessed := visitedPorts[key]; alreadyProcessed {
			continue
		}

		// Init port.
		var port = Port{
			DevDep:        p.DevDep,
			Parent:        p.NameVersion(),
			installReport: p.installReport,
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		// Then install the dependency itself if needed.
		installed, err := port.Installed()
		if err != nil {
			return err
		}

		// With --force --recursive, ports get reinstalled even if already
		// present, but each port still only needs to be reinstalled once per
		// top-level command — guard against the same port appearing under many parents.
		if !installed || (options.Force && options.Recursive) {
			// Always ensure sub-dependencies are installed first.
			// This ensures transitive dependencies are always available before installing the dependency.
			if err := port.installAllDependencies(options); err != nil {
				return err
			}

			if _, err := port.Install(options); err != nil {
				return err
			}

			visitedPorts[key] = true
		} else {
			visitedPorts[key] = true
			if p.installReport != nil {
				p.installReport.add(&port, "preinstalled")
				if err := port.collectInstalledDepsForReport(); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

func (p Port) installDevDependencies(options InstallOptions) error {
	for _, nameVersion := range p.MatchedConfig.DevDependencies {
		// Same name, version as parent and they are booth build with native toolchain, so skip.
		if (p.DevDep || p.HostDep) && p.NameVersion() == nameVersion {
			continue
		}

		// Compute key early to skip Init() for already-processed ports.
		key := visitedKeyOf(nameVersion, true, true)
		if _, alreadyProcessed := visitedPorts[key]; alreadyProcessed {
			continue
		}

		// Init port.
		var port = Port{
			DevDep:        true,
			HostDep:       true,
			Parent:        p.NameVersion(),
			installReport: p.installReport,
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		// Then install the dependency itself if needed.
		installed, err := port.Installed()
		if err != nil {
			return err
		}

		// With --force --recursive, ports get reinstalled even if already
		// present, but each port still only needs to be reinstalled once per
		// top-level command — guard against the same port appearing under many parents.
		if !installed || (options.Force && options.Recursive) {
			// Always ensure sub-dependencies are installed first, even if the dependency itself is preinstalled.
			// This ensures transitive dependencies are always available before installing the dependency.
			if err := port.installAllDependencies(options); err != nil {
				return err
			}

			if _, err := port.Install(options); err != nil {
				return err
			}

			visitedPorts[key] = true
		} else {
			visitedPorts[key] = true
			if p.installReport != nil {
				p.installReport.add(&port, "preinstalled")
				if err := port.collectInstalledDepsForReport(); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// collectInstalledDepsForReport recursively collects dependency entries into install report
// when a dependency is preinstalled and we skip real installation.
func (p Port) collectInstalledDepsForReport() error {
	if p.installReport == nil {
		return nil
	}

	// Collect dev_dependencies.
	for _, nameVersion := range p.MatchedConfig.DevDependencies {
		// Same name/version as parent and both are in native toolchain chain, skip.
		if (p.DevDep || p.HostDep) && p.NameVersion() == nameVersion {
			continue
		}

		// Skip Init() for already-visited ports.
		key := visitedKeyOf(nameVersion, true, true)
		if p.installReport.visitedPorts[key] {
			continue
		}
		p.installReport.visitedPorts[key] = true

		port := Port{
			DevDep:        true,
			HostDep:       true,
			Parent:        p.NameVersion(),
			installReport: p.installReport,
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		p.installReport.add(&port, "preinstalled")
		if err := port.collectInstalledDepsForReport(); err != nil {
			return err
		}
	}

	// Collect dependencies.
	for _, nameVersion := range p.MatchedConfig.Dependencies {
		name, _, _ := strings.Cut(nameVersion, "@")
		if name == p.Name {
			return fmt.Errorf("%s's dependencies contains circular dependency: %s", p.NameVersion(), name)
		}

		// Skip Init() for already-visited ports.
		key := visitedKeyOf(nameVersion, p.DevDep, false)
		if p.installReport.visitedPorts[key] {
			continue
		}
		p.installReport.visitedPorts[key] = true

		port := Port{
			DevDep:        p.DevDep,
			Parent:        p.NameVersion(),
			installReport: p.installReport,
		}
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		p.installReport.add(&port, "preinstalled")
		if err := port.collectInstalledDepsForReport(); err != nil {
			return err
		}
	}

	return nil
}

func (p Port) stagingDepsFiles(preparedRecord map[string]bool, stagingRoot string) error {
	for _, nameVersion := range p.MatchedConfig.DevDependencies {
		// Same name, version as parent and they are booth build with native toolchain, so skip.
		if (p.DevDep || p.HostDep) && p.NameVersion() == nameVersion {
			continue
		}

		// Ignore duplicated.
		if preparedRecord[visitedKeyOf(nameVersion, true, true)] {
			continue
		}

		// Init port.
		var port Port
		port.Parent = p.NameVersion()
		port.DevDep = true
		port.HostDep = true
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		// doInstallFromPackage strips the "<host>-dev/" prefix; dest must already
		// be stagingRoot/<host>-dev so PATH (tmp/celer/staging-xxx/<host>-dev/bin) finds tools.
		destDir := filepath.Join(stagingRoot, p.ctx.Platform().GetHostName()+"-dev")
		if port.MatchedConfig.BuildSystem != "nobuild" && !fileio.PathExists(port.PackageDir) {
			logger.PrintWarning("Dependency %s has no package dir %s, staging it will be skipped.",
				port.NameVersion(), port.PackageDir)
		}
		if err := port.doInstallFromPackageWithLinks(destDir); err != nil {
			return err
		}

		// Fixup pkg config files to use self-locating ${pcfiledir} prefix.
		if err := pc.FixupPkgConfigFile(destDir, dirs.WorkspaceDir); err != nil {
			return fmt.Errorf("failed to fixup pkg-config -> %w", err)
		}

		// Provider tmp deps recursively into the same staging root.
		preparedRecord[visitedKeyOf(nameVersion, true, true)] = true
		if err := port.stagingDepsFiles(preparedRecord, stagingRoot); err != nil {
			return err
		}

		logger.Printf(logger.Hint, "[✔] prepare deps %-15s -- [dev]\n", port.NameVersion())
	}

	for _, nameVersion := range p.MatchedConfig.Dependencies {
		name, _, _ := strings.Cut(nameVersion, "@")
		if name == p.Name {
			return fmt.Errorf("%s's dependencies contains circular dependency: %s", p.NameVersion(), nameVersion)
		}

		// Ignore duplicated.
		if preparedRecord[visitedKeyOf(nameVersion, p.DevDep, p.HostDep)] {
			continue
		}

		// Init port.
		var port Port
		port.DevDep = p.DevDep
		port.HostDep = p.DevDep || p.HostDep
		port.Parent = p.NameVersion()
		if err := port.Init(p.ctx, nameVersion); err != nil {
			return err
		}

		// Match doInstallFromPackage prefix stripping.
		destDir := filepath.Join(stagingRoot, p.ctx.LibraryFolder())
		if port.DevDep || port.HostDep {
			destDir = filepath.Join(stagingRoot, p.ctx.Platform().GetHostName()+"-dev")
		}
		if err := port.doInstallFromPackageWithLinks(destDir); err != nil {
			return err
		}

		// Fixup pkg config files to use self-locating ${pcfiledir} prefix.
		if err := pc.FixupPkgConfigFile(destDir, dirs.WorkspaceDir); err != nil {
			return fmt.Errorf("failed to fixup pkg-config -> %w", err)
		}

		// Provider tmp deps recursively into the same staging root.
		preparedRecord[visitedKeyOf(nameVersion, p.DevDep, p.HostDep)] = true
		if err := port.stagingDepsFiles(preparedRecord, stagingRoot); err != nil {
			return err
		}

		content := expr.If(port.DevDep || port.HostDep, "[✔] prepare deps %-15s -- [dev]\n", "[✔] prepare deps %s\n")
		logger.Printf(logger.Hint, content, port.NameVersion())
	}

	return nil
}

func (p *Port) bindStagingDir(stagingDir string) {
	// Bind the staging dirs, and expose them as expression variables.
	devTargetDir := filepath.Join(stagingDir, p.MatchedConfig.PortConfig.HostName+"-dev")
	targetDir := filepath.Join(stagingDir, p.MatchedConfig.PortConfig.LibraryDir)
	p.exprVars.Put("DEV_STAGING_DIR", devTargetDir)
	p.exprVars.Put("DEV_DEPS_DIR", devTargetDir)
	if p.MatchedConfig.DevDep || p.MatchedConfig.HostDev {
		p.exprVars.Put("STAGING_DIR", devTargetDir)
		p.exprVars.Put("DEPS_DIR", devTargetDir)
	} else {
		p.exprVars.Put("STAGING_DIR", targetDir)
		p.exprVars.Put("DEPS_DIR", targetDir)
	}

	// Synchronize vars from port to its buildConfig.
	for i := range p.BuildConfigs {
		p.BuildConfigs[i].ExprVars = p.exprVars
		p.BuildConfigs[i].PortConfig.StagingDir = stagingDir
	}
}

// installIntoVenv reports whether the installed package belongs in the Python
// venv. "python" ports always do; "pip" ports only when built for the host.
func (p Port) installIntoVenv() bool {
	if p.MatchedConfig.BuildSystem == "python" {
		return true
	}
	return p.MatchedConfig.BuildSystem == "pip" && (p.DevDep || p.HostDep)
}

func (p Port) writeTraceFile(installedFrom string) error {
	// Write installed files trace into its installation trace list.
	if err := fileio.MkdirAll(filepath.Dir(p.traceFile), os.ModePerm); err != nil {
		return fmt.Errorf("failed to create trace dir -> %w", err)
	}

	// no_install ports copy nothing into InstalledDir, so the trace must stay empty.
	var packageFiles []string
	if !p.Package.NoInstall {
		files, err := p.PackageFiles(p.PackageDir, p.ctx.Platform().GetName(), p.ctx.Project().GetName())
		if err != nil {
			return fmt.Errorf("failed to get package files -> %w", err)
		}

		// Keep the trace in sync with what installPackageFiles actually merged, so
		// `celer remove` never tries to delete files that were filtered out.
		packageFiles = p.filterRuntimeFiles(files)

		// For Python packages, transform paths to be relative to installed/.
		// PackageFiles returns "libraryDir/relative/path", we need "venv-x.y@project/relative/path".
		if p.installIntoVenv() {
			if buildtools.PythonTool == nil {
				return fmt.Errorf("python tool is not available for %s", p.NameVersion())
			}

			venvDir := buildtools.PythonTool.VenvDir()
			venvFolder, _ := filepath.Rel(dirs.InstalledDir, venvDir) // "venv-3.10@ros2"
			for i, file := range packageFiles {
				// Strip libraryDir prefix (same as doInstallFromPackage).
				if p.DevDep || p.HostDep {
					file = strings.TrimPrefix(file, p.ctx.Platform().GetHostName()+"-dev"+string(os.PathSeparator))
				} else {
					file = strings.TrimPrefix(file, filepath.Join(p.ctx.LibraryFolder(), string(os.PathSeparator)))
				}
				packageFiles[i] = filepath.Join(venvFolder, file)
			}
		}
	}

	if err := os.WriteFile(p.traceFile, []byte(strings.Join(packageFiles, "\n")), os.ModePerm); err != nil {
		return fmt.Errorf("failed to write trace file -> %w", err)
	}

	// Print install trace.
	logger.PrintPass("%s is installed from %s", p.NameVersion(), installedFrom)
	if p.Package.NoInstall {
		logger.PrintHint("No files installed (no_install is enabled)")
	} else if p.installIntoVenv() {
		logger.PrintHint("Location: %s", buildtools.PythonTool.VenvDir())
	} else {
		logger.PrintHint("Location: %s", p.InstalledDir)
	}

	return nil
}

// checkCPythonVersionConflict enforces the one-dimension python invariant:
// when the project declares [python] version, every cpython dependency must
// match it. conda python and the venv are both driven by [python] version, so
// this keeps cpython aligned with them too.
func (p *Port) checkCPythonVersionConflict() error {
	pythonConfig := p.ctx.Project().GetPythonConfig()
	if pythonConfig == nil || pythonConfig.GetVersion() == "" {
		return nil
	}

	cpythonVer := p.cpythonVersion()
	if cpythonVer == "" {
		return nil
	}

	cpythonMinor := expr.GetMinorVersion(cpythonVer)
	configuredMinor := expr.GetMinorVersion(pythonConfig.GetVersion())
	if cpythonMinor != configuredMinor {
		return fmt.Errorf("cpython version configured in port.toml %s does not match [python] version %s "+
			"in celer.toml (cpython minor %s vs configured minor %s); align them so conda python, "+
			"the venv, and cpython stay on one version",
			cpythonVer, pythonConfig.GetVersion(), cpythonMinor, configuredMinor)
	}
	return nil
}

func (p Port) cpythonVersion() string {
	for _, nameVersion := range p.MatchedConfig.Dependencies {
		if name, ver, ok := strings.Cut(nameVersion, "@"); ok && name == "cpython" && ver != "" {
			return ver
		}
	}
	for _, nameVersion := range p.MatchedConfig.DevDependencies {
		if name, ver, ok := strings.Cut(nameVersion, "@"); ok && name == "cpython" && ver != "" {
			return ver
		}
	}
	return ""
}

// preparePorts prepares every dependency tree rooted at ports before any
// compilation starts: it clones/restores all sources, checks the build tools,
// warms the meta cache.
func preparePorts(ports []*Port) error {
	for _, port := range ports {
		if err := port.Clone(); err != nil {
			return fmt.Errorf("failed to prepare source of %s -> %w", port.NameVersion(), err)
		}
	}

	// Checks the build tools and warms the meta cache for the whole dependency tree.
	for _, port := range ports {
		if port.Parent != "" {
			continue
		}
		if err := port.checkAllTools(); err != nil {
			return err
		}
		if err := port.preWarmMetaCache(); err != nil {
			return err
		}
	}

	return nil
}
