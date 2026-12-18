package dag

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/celer-pkg/celer/internal/git"
)

// TestParseDAG locks down what is checked before a build follows an exported DAG: the file
// must parse and the version that exported it must be readable, because Import switches to
// that very binary (restored from pkgcache) instead of running on.
func TestParseDAG(t *testing.T) {
	dir := t.TempDir()

	valid := filepath.Join(dir, "dag.json")
	content := `{
  "celer_version": "v0.0.0",
  "platform": "x86_64-linux-ubuntu-22.04-gcc-11.5.0",
  "project": "project_01",
  "build_type": "release",
  "target_nodes": [
    {"name_version": "zlib@1.3.1", "build_hash": "aa", "checksum": "bb", "dependencies": []},
    {"name_version": "fontconfig@2.16.0", "build_hash": "cc", "checksum": "dd", "dependencies": ["zlib@1.3.1"]}
  ]
}`
	if err := os.WriteFile(valid, []byte(content), os.ModePerm); err != nil {
		t.Fatal(err)
	}

	invalid := filepath.Join(dir, "invalid.json")
	if err := os.WriteFile(invalid, []byte("{"), os.ModePerm); err != nil {
		t.Fatal(err)
	}

	var tests = []struct {
		name    string
		path    string
		nodes   int
		wantErr bool
	}{
		{
			name:  "a valid schedule",
			path:  valid,
			nodes: 2,
		},
		{
			name:    "malformed json",
			path:    invalid,
			wantErr: true,
		},
		{
			name:    "missing file",
			path:    filepath.Join(dir, "not-exist.json"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, err := parseDag(tt.path)
			if tt.wantErr {
				if err == nil {
					t.Fatal("Parse() should fail")
				}
				return
			}

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if len(report.TargetNodes) != tt.nodes {
				t.Fatalf("Parse() returned %d nodes, want %d", len(report.TargetNodes), tt.nodes)
			}
			if report.CelerVersion != "v0.0.0" {
				t.Fatalf("Parse() returned celer version %q, want v0.0.0", report.CelerVersion)
			}
		})
	}
}

// TestPinRepo locks down that each config repo of a schedule moves to its own
// revision: conf and ports are pinned with different commits, so checking a repo
// against the other one's revision would leave it behind, and the port configs it
// reads would not be the ones the schedule hashed.
func TestPinRepo(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "ports")
	if output, err := exec.Command("git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init -> %s -> %v", output, err)
	}

	commit := func(message string) string {
		t.Helper()

		command := exec.Command("git", "-C", repo, "commit", "--allow-empty", "-m", message)
		command.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=celer", "GIT_AUTHOR_EMAIL=celer@example.com",
			"GIT_COMMITTER_NAME=celer", "GIT_COMMITTER_EMAIL=celer@example.com")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git commit -> %s -> %v", output, err)
		}

		hash, err := git.GetCommitHash(repo)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}

	older := commit("older")
	newer := commit("newer")

	// The repo sits on 'newer' while the schedule pins 'older', and conf is pinned to
	// 'newer': exactly the case that used to be read as "already at the revision".
	schedule := Dag{ConfRef: newer, PortsRef: older}
	if err := schedule.PinRepo("ports", repo, schedule.PortsRef); err != nil {
		t.Fatalf("PinRepo() error = %v", err)
	}

	current, err := git.GetCommitHash(repo)
	if err != nil {
		t.Fatal(err)
	}
	if current != older {
		t.Fatalf("PinRepo() left the repo at %s, want %s", current, older)
	}
}

// TestReportPlan locks down what a build takes from a schedule: the source revision
// pinned per port, the build hash expected per node, and the nodes pkgcache or
// direct installation supplies instead of building them.
func TestReportPlan(t *testing.T) {
	dag := Dag{
		TargetNodes: []node{
			{NameVersion: "fontconfig@2.16.0", BuildHash: "aa", Checksum: "bb", Dependencies: []string{"zlib@1.3.1"}},
			{NameVersion: "zlib@1.3.1", BuildHash: "cc"},
		},
		NoBuildNodes: []node{
			{NameVersion: "ros2@jazzy", BuildHash: "ff", Checksum: "gg"},
		},
		CachedNodes: []cachedNode{{NameVersion: "libpng@1.6.49", BuildHash: "ee", Checksum: "hh"}},
		LocalNodes:  []localNode{{NameVersion: "nasm@2.16.03", Checksum: "dd"}, {NameVersion: "m4@1.4.19"}},
	}

	// Only ports with a checksum are pinned: an empty revision would undo a pin
	// set by another source, and a port without one is never cloned anyway.
	pins := dag.PinSources()
	wantPins := map[string]string{
		"fontconfig@2.16.0": "bb",
		"ros2@jazzy":        "gg",
		"libpng@1.6.49":     "hh",
		"nasm@2.16.03":      "dd",
	}
	if !reflect.DeepEqual(pins, wantPins) {
		t.Fatalf("Pins() = %v, want %v", pins, wantPins)
	}

	hashes := dag.DagHashs()
	wantHashes := map[string]string{
		"fontconfig@2.16.0": "aa",
		"zlib@1.3.1":        "cc",
		"ros2@jazzy":        "ff",
		"libpng@1.6.49":     "ee",
	}
	if !reflect.DeepEqual(hashes, wantHashes) {
		t.Fatalf("BuildHashes() = %v, want %v", hashes, wantHashes)
	}
	cached := dag.DagCached()
	wantCached := map[string]bool{"libpng@1.6.49": true}
	if !reflect.DeepEqual(cached, wantCached) {
		t.Fatalf("CachedSet() = %v, want %v", cached, wantCached)
	}
	applied := dag.ApplyNodes()
	wantApplied := []string{"fontconfig@2.16.0", "zlib@1.3.1", "libpng@1.6.49", "ros2@jazzy"}
	if !reflect.DeepEqual(applied, wantApplied) {
		t.Fatalf("ApplyNodes() = %v, want %v", applied, wantApplied)
	}
}

// TestParseDagCachedNodes locks down both cached entry formats: older schedules
// stored "name@version" strings while new ones also carry the build hash and
// source checksum.
func TestParseDagCachedNodes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dag.json")
	content := `{
  "cached": [
    "libpng@1.6.49",
    {"name_version": "zlib@1.3.1", "build_hash": "aa", "checksum": "bb"}
  ],
  "no_build_nodes": [
    {"name_version": "ros2@jazzy", "build_hash": "cc", "checksum": "dd", "dependencies": []}
  ]
}`
	if err := os.WriteFile(path, []byte(content), os.ModePerm); err != nil {
		t.Fatal(err)
	}

	dag, err := parseDag(path)
	if err != nil {
		t.Fatalf("parseDag() error = %v", err)
	}
	wantCached := []cachedNode{
		{NameVersion: "libpng@1.6.49"},
		{NameVersion: "zlib@1.3.1", BuildHash: "aa", Checksum: "bb"},
	}
	if !reflect.DeepEqual(dag.CachedNodes, wantCached) {
		t.Fatalf("Cached = %v, want %v", dag.CachedNodes, wantCached)
	}
	if len(dag.NoBuildNodes) != 1 || dag.NoBuildNodes[0].NameVersion != "ros2@jazzy" {
		t.Fatalf("NoBuildNodes = %v, want ros2@jazzy", dag.NoBuildNodes)
	}
}
