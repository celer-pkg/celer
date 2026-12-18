package refs

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
)

// SourceType indicates how a port's source is fetched.
type SourceType string

const (
	SourceGit     SourceType = "git"
	SourceArchive SourceType = "archive"
	SourceVirtual SourceType = "virtual"
)

// ResolvedRef holds the resolved reference information for a single port.
type ResolvedRef struct {
	NameVersion    string
	SourceType     SourceType
	Url            string // effective URL (after build_config override)
	OriginalRef    string // ref as declared in port.toml
	Checksum       string // checksum field (if set, overrides ref)
	ResolvedCommit string // full 40-char commit hash (git only)
	Error          error  // non-nil if resolution failed
}

// PortInfo holds the minimal port information needed for ref resolution.
// This decouples the refs package from the configs package to avoid import cycles.
type PortInfo struct {
	NameVersion  string
	Url          string
	Ref          string
	Checksum     string
	RepoDir      string
	IsThirdParty bool
}

// ResolvePort resolves one port's reference into a ResolvedRef.
func ResolvePort(info PortInfo) ResolvedRef {
	result := ResolvedRef{
		NameVersion: info.NameVersion,
		Url:         info.Url,
		OriginalRef: info.Ref,
		Checksum:    info.Checksum,
	}

	// Virtual port: url is empty.
	if info.Url == "" {
		result.SourceType = SourceVirtual
		result.Url = "-"
		result.OriginalRef = "-"
		return result
	}

	// Git source: url ends in .git
	if strings.HasSuffix(info.Url, ".git") {
		result.SourceType = SourceGit
		commit, err := resolveGitRef(info)
		if err != nil {
			result.Error = err
		} else {
			result.ResolvedCommit = commit
		}
		return result
	}

	// Archive source: everything else.
	result.SourceType = SourceArchive
	return result
}

// ToResolvedRefs converts each PortInfo into a ResolvedRef using ResolvePort.
func ToResolvedRefs(ports []PortInfo) []ResolvedRef {
	results := make([]ResolvedRef, 0, len(ports))
	for _, info := range ports {
		results = append(results, ResolvePort(info))
	}
	return results
}

// resolveGitRef resolve ref's commit hash, but for third-party,
// no commit hash will be return if source was still not exist.
func resolveGitRef(info PortInfo) (string, error) {
	if info.Checksum != "" {
		return info.Checksum, nil
	}
	if git.IsFullCommitHash(info.Ref) {
		return info.Ref, nil
	}

	// THIRD-PARTY PORTS: Never query the remote. When the source is already
	// present locally, resolve the configured ref to its commit from the local
	// repo. Otherwise leave it unresolved; source restore/clone later uses the
	// configured ref through pkgcache first and only clones on a cache miss.
	if info.IsThirdParty {
		if info.Ref == "" {
			return "", nil
		}
		if info.RepoDir == "" || !fileio.PathExists(filepath.Join(info.RepoDir, ".git")) {
			return "", nil
		}
		commit, err := git.ResolveRefCommit(info.RepoDir, info.Ref)
		if err != nil {
			return "", fmt.Errorf("failed to resolve ref %q for %s from local repo -> %w",
				info.Ref, info.NameVersion, err)
		}
		return commit, nil
	}
	if info.Ref == "" {
		return git.GetRemoteHeadCommit(info.NameVersion, info.Url)
	}

	return git.GetRemoteRefCommit(info.NameVersion, info.Url, info.Ref)
}
