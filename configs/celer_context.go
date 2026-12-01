package configs

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/pkgcache"
)

func (c *Celer) ProxyHostPort() (host string, port int) {
	if c.configData.Proxy != nil {
		return c.configData.Proxy.Host, c.configData.Proxy.Port
	}

	return "", 0
}

func (c *Celer) Version() string {
	return Version
}

func (c *Celer) ConfRepoUrl() string {
	if url := strings.TrimSpace(c.Main.ConfUrl); url != "" {
		return url
	}

	if fileio.PathExists(filepath.Join(dirs.ConfDir, ".git")) {
		if url, err := git.GetRepoUrl(dirs.ConfDir); err == nil {
			return strings.TrimSpace(url)
		}
	}

	return ""
}

func (c *Celer) ConfUrlRef() (string, string, error) {
	if !fileio.PathExists(filepath.Join(dirs.ConfDir, ".git")) {
		return "", "", fmt.Errorf("no conf repo in the workspace: initialize it with 'celer init --url=<conf repo>' first")
	}

	// Read conf repo repoUrl.
	repoUrl, err := git.GetRepoUrl(dirs.ConfDir)
	if err != nil {
		return "", "", fmt.Errorf("cannot get conf repo url -> %w", err)
	}

	// Read the checked out commit, not the remote branch latest commit hash.
	commit, err := git.GetCommitHash(dirs.ConfDir)
	if err != nil {
		return "", "", fmt.Errorf("failed to read the conf repo commit hash -> %w", err)
	}

	return repoUrl, commit, nil
}

func (c *Celer) PortsUrlRef() (string, string, error) {
	if !fileio.PathExists(filepath.Join(dirs.PortsDir, ".git")) {
		return "", "", fmt.Errorf("no ports repo in the workspace: initialize it with 'celer init --url=<conf repo>' first")
	}

	// Read ports repo repoUrl.
	repoUrl, err := git.GetRepoUrl(dirs.PortsDir)
	if err != nil {
		return "", "", fmt.Errorf("cannot get ports repo url -> %w", err)
	}

	// Read the checked out commit, not the remote branch latest commit hash.
	commit, err := git.GetCommitHash(dirs.PortsDir)
	if err != nil {
		return "", "", fmt.Errorf("failed to read the ports repo commit hash -> %w", err)
	}

	return repoUrl, commit, nil
}

func (c *Celer) Platform() context.Platform {
	return &c.platform
}

func (c *Celer) Project() context.Project {
	return &c.project
}

// BuildType returns lower case build type.
func (c *Celer) BuildType() string {
	return c.Main.BuildType
}

func (c *Celer) LibraryFolder() string {
	return filepath.Join(c.platform.Name, c.project.Name, c.Main.BuildType)
}

func (c *Celer) Downloads() string {
	return expr.If(c.Main.Downloads != "", c.Main.Downloads, dirs.DownloadsDir)
}

func (c *Celer) RootFS() context.RootFS {
	if c.platform.RootFS == nil {
		return nil
	}
	return c.platform.RootFS
}

func (c *Celer) Jobs() int {
	return c.Main.Jobs
}

func (c *Celer) Offline() bool {
	return c.Main.Offline
}

func (c *Celer) PkgCache() pkgcache.PkgCache {
	if c.configData.PkgCache == nil {
		return nil
	}

	return c.configData.PkgCache
}

func (c *Celer) DevCache() pkgcache.DevCache {
	return c.devCache
}

func (c *Celer) Verbose() bool {
	return c.Main.Verbose
}

func (c *Celer) InstalledDir() string {
	return filepath.Join(dirs.WorkspaceDir, "installed", c.LibraryFolder())
}

func (c *Celer) InstalledDevDir() string {
	return filepath.Join(dirs.WorkspaceDir, "installed", c.Platform().GetHostName()+"-dev")
}

func (c *Celer) CCacheEnabled() bool {
	return c.configData.CCache != nil && c.configData.CCache.Enabled
}

func (c *Celer) ExprVars() *context.ExprVars {
	return &c.exprVars
}

func (c *Celer) Features() context.Features {
	if c.configData.Features != nil {
		return c.configData.Features
	}

	return nil
}
