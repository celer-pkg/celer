package dag

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/logger"
)

// node is one node of a distributed build.
type node struct {
	NameVersion  string   `json:"name_version"`
	BuildHash    string   `json:"build_hash"`
	Checksum     string   `json:"checksum"`
	Dependencies []string `json:"dependencies"`
	buildSystem  string   `json:"-"`
}

func (n node) buildRequired() bool {
	return n.buildSystem != "nobuild" && n.buildSystem != "prebuilt"
}

// cachedNode is a node the schedule does not build because its artifact is
// already in pkgcache. Schedules record its build hash and source revision so
// --apply-dag can validate and pin it. Older schedules stored only the
// name@version string.
type cachedNode struct {
	NameVersion string `json:"name_version"`
	BuildHash   string `json:"build_hash"`
	Checksum    string `json:"checksum"`
}

func (c *cachedNode) UnmarshalJSON(data []byte) error {
	var nameVersion string
	if err := json.Unmarshal(data, &nameVersion); err == nil {
		c.NameVersion = nameVersion
		return nil
	}
	type plain cachedNode
	return json.Unmarshal(data, (*plain)(c))
}

// localNode is a dev/host dependency of the graph. It is not scheduled (every
// agent builds it locally), but its source revision is pinned like the scheduled
// nodes so that no agent has to resolve - or clone - it again.
type localNode struct {
	NameVersion string `json:"name_version"`
	Checksum    string `json:"checksum"`
}

// Dag is the machine readable build DAG consumed by an external
// orchestrator (see deploy/jenkins/README.md).
type Dag struct {
	CelerVersion string            `json:"celer_version"`
	ConfUrl      string            `json:"conf_url"`
	ConfRef      string            `json:"conf_ref"`
	PortsUrl     string            `json:"ports_url"`
	PortsRef     string            `json:"ports_ref"`
	Platform     string            `json:"platform"`
	Project      string            `json:"project"`
	BuildType    string            `json:"build_type"`
	PkgCache     *configs.PkgCache `json:"pkgcache"`

	// TargetNodes are the packages an agent has to build.
	TargetNodes []node `json:"target_nodes,omitempty"`

	// NoBuildNodes are the nodes that need no compilation (nobuild or prebuilt).
	NoBuildNodes []node `json:"no_build_nodes,omitempty"`

	// LocalNodes are the dev/host dependencies each agent builds for itself.
	LocalNodes []localNode `json:"local_nodes,omitempty"`

	// CachedNodes are the nodes whose artifact is already in pkgcache.
	CachedNodes []cachedNode `json:"cached,omitempty"`
}

func (d Dag) ApplyNodes() []string {
	nodes := make([]string, 0, len(d.TargetNodes)+len(d.CachedNodes)+len(d.NoBuildNodes))
	for _, node := range d.TargetNodes {
		nodes = append(nodes, node.NameVersion)
	}
	for _, node := range d.CachedNodes {
		nodes = append(nodes, node.NameVersion)
	}
	for _, node := range d.NoBuildNodes {
		nodes = append(nodes, node.NameVersion)
	}
	return nodes
}

func (d Dag) PinRepo(repoName, repoDir, repoRef string) error {
	if repoRef == "" {
		return fmt.Errorf("'%s' ref is empty", repoName)
	}
	if !fileio.PathExists(filepath.Join(repoDir, ".git")) {
		return fmt.Errorf("no '%s' repo in the workspace, please init celer first", repoName)
	}

	// Clean repo if modified locally.
	modified, err := git.IsModified(repoDir)
	if err != nil {
		return fmt.Errorf("failed to inspect the '%s' repo -> %w", repoName, err)
	}
	if modified {
		if err := git.CleanRepo(repoName, repoDir); err != nil {
			return err
		}
	}

	// No need to reset hard to commit if already at the commit.
	current, err := git.GetCommitHash(repoDir)
	if err != nil {
		return fmt.Errorf("failed to read the '%s' revision -> %w", repoName, err)
	}
	if current == repoRef {
		logger.PrintInfo("'%s' repo is at the schedule's revision '%s'", repoName, current)
		return nil
	}

	// HardReset resets, and fetches from origin when the revision is not local yet.
	logger.PrintInfo("git reset --hard the '%s' repo from '%s' to the schedule's revision '%s'", repoName, current, repoRef)
	if err := git.HardReset(repoDir, repoRef); err != nil {
		return fmt.Errorf("failed to git reset --hard the '%s' repo to '%s' -> %w", repoName, repoRef, err)
	}
	return nil
}

// PinSources returns the source revision every port of the schedule is pinned to: the
// scheduled and cached nodes, the nodes that need no build, plus the dev/host
// dependencies each agent builds locally.
func (d Dag) PinSources() map[string]string {
	pins := make(map[string]string, len(d.TargetNodes)+len(d.CachedNodes)+len(d.NoBuildNodes)+len(d.LocalNodes))
	for _, node := range d.TargetNodes {
		if node.Checksum != "" {
			pins[node.NameVersion] = node.Checksum
		}
	}
	for _, node := range d.CachedNodes {
		if node.Checksum != "" {
			pins[node.NameVersion] = node.Checksum
		}
	}
	for _, node := range d.NoBuildNodes {
		if node.Checksum != "" {
			pins[node.NameVersion] = node.Checksum
		}
	}
	for _, dep := range d.LocalNodes {
		if dep.Checksum != "" {
			pins[dep.NameVersion] = dep.Checksum
		}
	}
	return pins
}

// DagHashs returns the build hash expected for every node that records one.
func (d Dag) DagHashs() map[string]string {
	hashes := make(map[string]string, len(d.TargetNodes)+len(d.CachedNodes)+len(d.NoBuildNodes))
	for _, node := range d.TargetNodes {
		hashes[node.NameVersion] = node.BuildHash
	}
	for _, node := range d.CachedNodes {
		if node.BuildHash != "" {
			hashes[node.NameVersion] = node.BuildHash
		}
	}
	for _, node := range d.NoBuildNodes {
		if node.BuildHash != "" {
			hashes[node.NameVersion] = node.BuildHash
		}
	}
	return hashes
}

// DagCached returns the nodes the schedule reports as already present in pkgcache.
func (d Dag) DagCached() map[string]bool {
	cached := make(map[string]bool, len(d.CachedNodes))
	for _, node := range d.CachedNodes {
		cached[node.NameVersion] = true
	}
	return cached
}
