package dag

import (
	"reflect"
	"testing"

	celerctx "github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/pkgcache"
)

type fakeDagContext struct {
	celerctx.Context
	pkgCache pkgcache.PkgCache
}

func (c fakeDagContext) PkgCache() pkgcache.PkgCache {
	return c.pkgCache
}

type fakeDagPkgCache struct {
	pkgcache.PkgCache
	artifacts pkgcache.AritifactCache
}

func (c fakeDagPkgCache) GetArtifactCache() pkgcache.AritifactCache {
	return c.artifacts
}

type fakeDagArtifacts struct {
	pkgcache.AritifactCache
	existing map[string]bool
}

func (c fakeDagArtifacts) Exists(nameVersion, buildhash string) (bool, error) {
	return c.existing[nameVersion+"/"+buildhash], nil
}

// TestClassifyNodesSkipsNoBuildNodes locks down that nobuild and prebuilt nodes
// never become agent jobs, whether pkgcache is configured, ignored, or absent.
func TestClassifyNodesSkipsNoBuildNodes(t *testing.T) {
	nodes := []node{
		{NameVersion: "cmake@3.30.0", BuildHash: "h1", Checksum: "c1", buildSystem: "cmake"},
		{NameVersion: "mcap@1.4.1", BuildHash: "h2", Checksum: "c2", buildSystem: "nobuild"},
		{NameVersion: "ros2@jazzy", BuildHash: "h3", Checksum: "c3", buildSystem: "prebuilt"},
	}

	t.Run("without pkgcache", func(t *testing.T) {
		if _, _, _, err := classifyNodes(fakeDagContext{}, nodes, false); err == nil {
			t.Fatal("classifyNodes() = nil error, want error")
		}
	})

	t.Run("without artifact cache", func(t *testing.T) {
		ctx := fakeDagContext{pkgCache: fakeDagPkgCache{}}
		if _, _, _, err := classifyNodes(ctx, nodes, false); err == nil {
			t.Fatal("classifyNodes() = nil error, want error")
		}
	})

	t.Run("with pkgcache", func(t *testing.T) {
		ctx := fakeDagContext{pkgCache: fakeDagPkgCache{artifacts: fakeDagArtifacts{
			existing: map[string]bool{
				"cmake@3.30.0/h1": true,
				"mcap@1.4.1/h2":   true,
			},
		}}}
		targets, cached, noBuild, err := classifyNodes(ctx, nodes, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(targets) != 0 {
			t.Fatalf("targets = %v, want empty", nodeNames(targets))
		}
		wantCached := []cachedNode{{NameVersion: "cmake@3.30.0", BuildHash: "h1", Checksum: "c1"}}
		if !reflect.DeepEqual(cached, wantCached) {
			t.Fatalf("cached = %v, want %v", cached, wantCached)
		}
		if got := nodeNames(noBuild); !reflect.DeepEqual(got, []string{"mcap@1.4.1", "ros2@jazzy"}) {
			t.Fatalf("noBuild = %v, want [mcap@1.4.1 ros2@jazzy]", got)
		}
	})

	t.Run("ignoring pkgcache", func(t *testing.T) {
		ctx := fakeDagContext{pkgCache: fakeDagPkgCache{artifacts: fakeDagArtifacts{
			existing: map[string]bool{"cmake@3.30.0/h1": true},
		}}}
		targets, cached, noBuild, err := classifyNodes(ctx, nodes, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := nodeNames(targets); !reflect.DeepEqual(got, []string{"cmake@3.30.0"}) {
			t.Fatalf("targets = %v, want [cmake@3.30.0]", got)
		}
		if len(cached) != 0 {
			t.Fatalf("cached = %v, want empty", cached)
		}
		if got := nodeNames(noBuild); !reflect.DeepEqual(got, []string{"mcap@1.4.1", "ros2@jazzy"}) {
			t.Fatalf("noBuild = %v, want [mcap@1.4.1 ros2@jazzy]", got)
		}
	})
}

func nodeNames(nodes []node) []string {
	names := make([]string, 0, len(nodes))
	for _, node := range nodes {
		names = append(names, node.NameVersion)
	}
	return names
}
