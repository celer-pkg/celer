package configs

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/celer-pkg/celer/buildsystems"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/errors"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/logger"
	"github.com/celer-pkg/celer/internal/refs"
	"github.com/celer-pkg/celer/pkgcache"
	"github.com/celer-pkg/celer/pkgcache/meta"

	"github.com/BurntSushi/toml"
)

// metaResult caches the result of buildMeta for a given port identity.
type metaResult struct {
	meta string
	err  error
}

// Caches keyed by "nameVersion|native". These are process-lifetime:
// within a single celer invocation, port.toml content and git commits don't
// change, so buildMeta/GenPortTomlString/GetCommitHash are pure functions of
// their arguments.
var (
	buildMetaCache     sync.Map // key: string -> metaResult
	portTomlCache      sync.Map // key: string -> metaResult
	commitHashCache    sync.Map // key: string -> metaResult
	buildConfigCache   sync.Map // key: string -> *meta.BuildConfig
	hostSupportedCache sync.Map // key: string -> bool
)

// ResetMetaCache clears all metadata caches. Called at the start of each celer
// command to avoid stale data across invocations.
func ResetMetaCache() {
	buildMetaCache.Clear()
	portTomlCache.Clear()
	commitHashCache.Clear()
	buildConfigCache.Clear()
	hostSupportedCache.Clear()
	meta.ResetMetaCache()
}

// BuildHash returns the pkgcache build hash of this port: the sha-256 of its
// recursive meta.
func (p Port) BuildHash() (string, error) {
	metaData, err := p.BuildMeta()
	if err != nil {
		return "", err
	}

	return p.meta2hash(metaData), nil
}

// ResolveSource returns the source identity used by the build hash:
//
//   - It returns the configured checksum if set.
//   - Otherwise it resolves the configured ref to a commit hash. Third-party
//     ports only resolve against the local repo; other ports ask the remote.
//     Annotated tags are replaced by their real commit hash.
//   - If the ref cannot be resolved locally yet, it materializes the source
//     (restoring from pkgcache, or cloning/downloading it) and reads the result.
func (p Port) ResolveSource() (string, error) {
	if p.Package.Checksum != "" {
		return p.Package.Checksum, nil
	}

	var (
		repoDir      string
		isThirdParty bool
	)
	if p.MatchedConfig != nil {
		repoDir = p.MatchedConfig.PortConfig.RepoDir
		isThirdParty = p.MatchedConfig.PortConfig.IsThirdParty()
	}

	resolved := refs.ResolvePort(refs.PortInfo{
		NameVersion:  p.NameVersion(),
		Url:          p.Package.Url,
		Ref:          p.Package.Ref,
		RepoDir:      repoDir,
		IsThirdParty: isThirdParty,
	})
	if resolved.ResolvedCommit != "" {
		return resolved.ResolvedCommit, nil
	}
	if resolved.Error != nil {
		return "", fmt.Errorf("failed to resolve source of %s -> %w", p.NameVersion(), resolved.Error)
	}

	return p.GetCommitHash(p.NameVersion(), p.DevDep || p.HostDep)
}

func (p Port) meta2hash(metaData string) string {
	checksum := sha256.Sum256([]byte(metaData))
	return fmt.Sprintf("%x", checksum)
}

// explainCacheMiss tells why a cached artifact was not restored: it diffs the newest
// cached meta of the port (same platform/project/build type) against the meta computed
// from this workspace. Nothing is printed when the port was never cached.
func (p Port) explainCacheMiss(cache pkgcache.AritifactCache, buildhash string) {
	cachedMeta, cachedHash, found, err := cache.LatestMeta(p.NameVersion())
	if err != nil {
		logger.PrintWarning("Failed to read the cached meta of %s -> %s.", p.NameVersion(), err)
		return
	}
	if !found {
		logger.PrintWarning("No cached build found for %s to compare with.", p.NameVersion())
		return
	}
	if cachedHash == buildhash {
		return
	}

	localMeta, err := p.BuildMeta()
	if err != nil {
		logger.PrintWarning("Failed to computer the build meta of %s -> %s.", p.NameVersion(), err)
		return
	}

	p.reportMismatch(p.NameVersion()+" cache mismatch",
		"No cached artifact matches, compared with the newest cached, it'll build from source:",
		cachedHash, buildhash, cachedMeta, []byte(localMeta))
}

// reportMismatch prints the meta diff between the cached/installed meta and the
// one computed from this workspace.
func (p Port) reportMismatch(title, headline, cachedHash, workspaceHash string, left, right []byte) {
	diff, diffErr := git.SprintDiff(left, right)
	if diffErr != nil {
		logger.PrintWarning("Failed to diff the build meta of '%s' -> %s.", p.NameVersion(), diffErr)
		return
	}
	if diff == "" {
		return
	}

	logPath := p.MatchedConfig.GetLogPath("mismatch")
	plain, plainErr := git.SprintDiffPlain(left, right)
	if plainErr != nil {
		logger.PrintWarning("Failed to write mismatch log '%s' -> %s.", logPath, plainErr)
		return
	}

	if err := os.MkdirAll(filepath.Dir(logPath), os.ModePerm); err != nil {
		logger.PrintWarning("Failed to mkdir log '%s' -> %s.", logPath, err)
		return
	}

	mismatchText := func(headline, diff string) string {
		return fmt.Sprintf("%s\n%s\nNote: '-' is the meta that cached, '+' is what this workspace computes.",
			headline, diff)
	}

	content := fmt.Sprintf("# %s\n# cached build hash:    %s\n# workspace build hash: %s\n\n%s\n",
		title, cachedHash, workspaceHash, mismatchText(headline, plain))
	plainErr = os.WriteFile(logPath, []byte(content), 0o644)
	logger.PrintWarning("%s\nDetails: %s.", mismatchText(headline, diff), logPath)
}

// BuildMeta returns the text the build hash is computed from.
func (p Port) BuildMeta() (string, error) {
	// Try find prebuilt meta from cache first.
	key := fmt.Sprintf("%s|%t", p.NameVersion(), p.DevDep || p.HostDep)
	if v, ok := buildMetaCache.Load(key); ok {
		r := v.(metaResult)
		return r.meta, r.err
	}

	// Computer meta and save into cache.
	platformName := expr.If(p.DevDep || p.HostDep, p.ctx.Platform().GetHostName(), p.ctx.Platform().GetName())
	port := meta.Port{
		NameVersion: p.NameVersion(),
		Platform:    platformName,
		Project:     p.ctx.Project().GetName(),
		DevDep:      p.DevDep,
		HostDev:     p.HostDep,
		BuildConfig: p.toPkgCacheBuildConfig(p.MatchedConfig, p.portFile),
		Callbacks:   p,
	}

	// Don't cache ErrRepoNotExit — the repo may be cloned later in the same run.
	result, err := port.BuildMeta()
	if err == nil || !errors.Is(err, errors.ErrRepoNotExit) {
		buildMetaCache.Store(key, metaResult{meta: result, err: err})
	}
	return result, err
}

func (c Port) GenPlatformTomlString() (string, error) {
	if c.DevDep || c.HostDep {
		// Host/dev packages should describe the native host side instead of the
		// target cross toolchain/rootfs from the workspace platform config.
		// The workspace dir is part of the description for dev tools so it
		// makes their dev cache buildhash workspace-specific.
		bytes, err := toml.Marshal(struct {
			Name         string `toml:"name"`
			HostDev      bool   `toml:"host_dev,omitempty"`
			WorkspaceDir string `toml:"workspace_dir,omitempty"`
		}{
			Name:         c.ctx.Platform().GetHostName(),
			HostDev:      true,
			WorkspaceDir: dirs.WorkspaceDir,
		})
		if err != nil {
			return "", fmt.Errorf("failed to marshal host platform %s -> %w", c.ctx.Platform().GetHostName(), err)
		}
		return string(bytes), nil
	}

	bytes, err := toml.Marshal(c.ctx.Platform())
	if err != nil {
		return "", fmt.Errorf("failed to marshal platform %s -> %w", c.ctx.Platform().GetName(), err)
	}
	return string(bytes), nil
}

func (p Port) GenPortTomlString(nameVersion string, devDep bool) (string, error) {
	// The result depends only on the port's own on-disk config (loaded by Init
	// below), so key by nameVersion and devDep.
	key := fmt.Sprintf("%s|%t", nameVersion, devDep)
	if v, ok := portTomlCache.Load(key); ok {
		r := v.(metaResult)
		return r.meta, r.err
	}

	// Store err if init port failed.
	var port = Port{DevDep: devDep}
	if err := port.Init(p.ctx, nameVersion); err != nil {
		portTomlCache.Store(key, metaResult{err: err})
		return "", err
	}

	// The build type is one of the key fields to identify a build config.
	matchedConfig := port.MatchedConfig
	if matchedConfig.BuildType == "" {
		matchedConfig.BuildType = p.ctx.BuildType()
	}
	port.BuildConfigs = []buildsystems.BuildConfig{*matchedConfig}

	// Resolve the source to an immutable value for metadata.
	// Prefer the port's own configured checksum; otherwise resolve the commit.
	if port.Package.Checksum != "" {
		port.Package.Ref = port.Package.Checksum
	} else {
		commit, err := port.GetCommitHash(nameVersion, devDep)
		if err != nil {
			// Don't cache ErrRepoNotExit — the repo may be cloned later.
			if !errors.Is(err, errors.ErrRepoNotExit) {
				portTomlCache.Store(key, metaResult{err: err})
			}
			return "", err
		}
		if commit != "" {
			port.Package.Ref = commit
		}
	}
	port.Package.Checksum = ""
	port.Package.Depth = 0

	// Only export the matched build config for current platform.
	bytes, err := toml.Marshal(port)
	if err != nil {
		portTomlCache.Store(key, metaResult{err: err})
		return "", fmt.Errorf("failed to marshal port %s -> %w", nameVersion, err)
	}
	result := string(bytes)
	portTomlCache.Store(key, metaResult{meta: result})
	return result, nil
}

// GetCommitHash try to get commit hash from `commitHashCache` first,
// if not exist then get it by calling `doGetCommitHash`.
func (p Port) GetCommitHash(nameVersion string, native bool) (string, error) {
	key := nameVersion
	if v, ok := commitHashCache.Load(key); ok {
		r := v.(metaResult)
		return r.meta, r.err
	}

	// Resolves a port's source identity by clone/download its source.
	result, err := p.doGetCommitHash(nameVersion, native)
	if err != nil {
		return "", err
	}

	commitHashCache.Store(key, metaResult{meta: result, err: err})
	return result, nil
}

// doGetCommitHash resolves a port's source identity.
//
//   - Git sources: ensure the repo exists locally (restore or clone it if
//     missing) and return its checked-out commit.
//   - Archive sources: download the archive if missing and return its SHA256 checksum.
//   - Virtual ports: return an empty string.
//
// native marks the port as a host/dev dependency when it is initialized.
func (p Port) doGetCommitHash(nameVersion string, native bool) (string, error) {
	var port = Port{DevDep: native}
	if err := port.Init(p.ctx, nameVersion); err != nil {
		return "", err
	}

	// No commit hash for virtual project.
	if port.Package.Url == "" {
		return "", nil
	}

	// Get commit hash or archive checksum.
	if strings.HasSuffix(port.Package.Url, ".git") {
		// Git clone repo if missing.
		if !fileio.PathExists(port.MatchedConfig.PortConfig.RepoDir) {
			if err := port.MatchedConfig.Clone(
				port.Package.Url,
				port.Package.Ref,
				port.Package.Archive,
				port.Package.Depth,
			); err != nil {
				return "", fmt.Errorf("failed to clone repo %s -> %w", nameVersion, err)
			}
		}

		// Read local git repo commit.
		commit, err := git.GetCommitHash(port.MatchedConfig.PortConfig.RepoDir)
		if err != nil {
			return "", fmt.Errorf("failed to read git commit hash -> %w", err)
		}
		return commit, nil
	} else {
		// Get archive file path.
		var filePath string
		if after, ok := strings.CutPrefix(port.Package.Url, "file:///"); ok {
			filePath = after
		} else {
			archive := expr.If(port.Package.Archive != "", port.Package.Archive, filepath.Base(port.Package.Url))
			filePath = filepath.Join(p.ctx.Downloads(), archive)
		}

		// Download source archive if missing.
		if !fileio.PathExists(filePath) {
			if err := os.RemoveAll(port.MatchedConfig.PortConfig.RepoDir); err != nil {
				return "", err
			}
			archive := expr.If(port.Package.Archive != "", port.Package.Archive, filepath.Base(port.Package.Url))
			if err := port.MatchedConfig.Clone(
				port.Package.Url,
				port.Package.Ref,
				archive,
				port.Package.Depth,
			); err != nil {
				return "", fmt.Errorf("failed to download %s -> %w", nameVersion, err)
			}
		}

		// Calculate checksum of archive file.
		commit, err := fileio.SHA256Sum(filePath)
		if err != nil {
			return "", fmt.Errorf("failed to get checksum of archive %s -> %w", nameVersion, err)
		}
		return commit, nil
	}
}

func (p Port) GetBuildConfig(nameVersion string, native bool) (*meta.BuildConfig, error) {
	key := fmt.Sprintf("%s|%t", nameVersion, native)
	if v, ok := buildConfigCache.Load(key); ok {
		return v.(*meta.BuildConfig), nil
	}

	var port = Port{DevDep: native, HostDep: native}
	if err := port.Init(p.ctx, nameVersion); err != nil {
		return nil, err
	}

	config := p.toPkgCacheBuildConfig(port.MatchedConfig, port.portFile)
	buildConfigCache.Store(key, &config)
	return &config, nil
}

// CheckHostSupported Host supported means that the port can be built natively.
func (p Port) CheckHostSupported(nameVersion string) bool {
	if v, ok := hostSupportedCache.Load(nameVersion); ok {
		return v.(bool)
	}

	var port = Port{DevDep: true}
	if err := port.Init(p.ctx, nameVersion); err != nil {
		return false
	}

	supported := port.IsHostSupported()
	hostSupportedCache.Store(nameVersion, supported)
	return supported
}

func (p Port) toPkgCacheBuildConfig(buildConfig *buildsystems.BuildConfig, portFile string) meta.BuildConfig {
	return meta.BuildConfig{
		Patches:         append([]string{}, buildConfig.Patches...),
		Dependencies:    append([]string{}, buildConfig.Dependencies...),
		DevDependencies: append([]string{}, buildConfig.DevDependencies...),
		BuildTools:      buildConfig.CheckTools(),
		PortFile:        portFile,
	}
}
