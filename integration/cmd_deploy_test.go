package integration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/celer-pkg/celer/buildsystems"
	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/git"
	"github.com/celer-pkg/celer/internal/refs"

	"github.com/spf13/cobra"
)

func TestDeployCmd_ArgsValidation(t *testing.T) {
	dirs.RemoveAllForTest()

	tests := []struct {
		name                 string
		args                 []string
		setSnapshot          bool
		snapshotValue        string
		expectError          bool
		expectedSnapshotPath string
	}{
		{
			name:        "default_no_snapshot_should_succeed",
			args:        []string{},
			expectError: false,
		},
		{
			name:        "positional_args_should_fail",
			args:        []string{"unexpected"},
			expectError: true,
		},
		{
			name:          "empty_snapshot_should_fail",
			setSnapshot:   true,
			snapshotValue: "",
			expectError:   true,
		},
		{
			name:                 "dot_snapshot_should_succeed",
			setSnapshot:          true,
			snapshotValue:        ".",
			expectError:          false,
			expectedSnapshotPath: filepath.Clean("."),
		},
		{
			name:                 "parent_snapshot_should_succeed",
			setSnapshot:          true,
			snapshotValue:        "..",
			expectError:          false,
			expectedSnapshotPath: filepath.Clean(".."),
		},
		{
			name:                 "escape_workspace_should_succeed",
			setSnapshot:          true,
			snapshotValue:        "../snapshots/2026-02-21",
			expectError:          false,
			expectedSnapshotPath: filepath.Clean("../snapshots/2026-02-21"),
		},
		{
			name:                 "absolute_snapshot_should_succeed",
			setSnapshot:          true,
			snapshotValue:        filepath.Join(dirs.WorkspaceDir, "snapshots", "2026-02-21"),
			expectError:          false,
			expectedSnapshotPath: filepath.Clean(filepath.Join(dirs.WorkspaceDir, "snapshots", "2026-02-21")),
		},
		{
			name:                 "valid_relative_snapshot_should_succeed",
			setSnapshot:          true,
			snapshotValue:        "snapshots/../snapshots/2026-02-21",
			expectError:          false,
			expectedSnapshotPath: filepath.Clean("snapshots/../snapshots/2026-02-21"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			deploy := &deployCmd{}
			cmd := deploy.Command(configs.NewCeler())

			if test.setSnapshot {
				if err := cmd.Flags().Set("snapshot", test.snapshotValue); err != nil {
					t.Fatalf("failed to set --snapshot: %v", err)
				}
			}

			err := cmd.Args(cmd, test.args)
			if test.expectError && err == nil {
				t.Fatal("expected args validation error")
			}
			if !test.expectError && err != nil {
				t.Fatalf("expected args validation success, got: %v", err)
			}

			if test.expectedSnapshotPath != "" && deploy.SnapshotPath != test.expectedSnapshotPath {
				t.Fatalf("expected cleaned snapshot path %s, got %s", test.expectedSnapshotPath, deploy.SnapshotPath)
			}
		})
	}
}

func TestDeployCmd_DryRunValidation(t *testing.T) {
	tests := []struct {
		name      string
		flags     map[string]string
		expectErr bool
	}{
		{name: "dryrun_alone", flags: map[string]string{"dryrun": "true"}},
		{name: "dryrun_with_strip", flags: map[string]string{"dryrun": "true", "strip": "true"}, expectErr: true},
		{name: "dryrun_with_snapshot", flags: map[string]string{"dryrun": "true", "snapshot": "snap"}, expectErr: true},
		{name: "dryrun_with_export_dag", flags: map[string]string{"dryrun": "true", "export-dag": "dag.json"}, expectErr: true},
		{name: "dryrun_with_apply_dag", flags: map[string]string{"dryrun": "true", "apply-dag": "dag.json"}, expectErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			deploy := &deployCmd{}
			cmd := deploy.Command(configs.NewCeler())
			for key, value := range test.flags {
				if err := cmd.Flags().Set(key, value); err != nil {
					t.Fatalf("failed to set --%s: %v", key, err)
				}
			}

			err := cmd.Args(cmd, nil)
			if test.expectErr && err == nil {
				t.Fatal("expected validation error")
			}
			if !test.expectErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

func TestDeployCmd_Completion(t *testing.T) {
	dirs.RemoveAllForTest()

	deploy := deployCmd{}
	cmd := deploy.Command(configs.NewCeler())

	tests := []struct {
		name       string
		toComplete string
		expected   []string
	}{
		{
			name:       "complete_long_force_flag",
			toComplete: "--fo",
			expected:   []string{"--force"},
		},
		{
			name:       "complete_short_force_flag",
			toComplete: "-f",
			expected:   []string{"-f"},
		},
		{
			name:       "complete_snapshot_flag",
			toComplete: "--sna",
			expected:   []string{"--snapshot"},
		},
		{
			name:       "complete_dryrun_flag",
			toComplete: "--dry",
			expected:   []string{"--dryrun"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			suggestions, directive := deploy.Completion(cmd, []string{}, test.toComplete)

			if directive != cobra.ShellCompDirectiveNoFileComp {
				t.Fatalf("expected directive %v, got %v", cobra.ShellCompDirectiveNoFileComp, directive)
			}

			for _, expected := range test.expected {
				if !slices.Contains(suggestions, expected) {
					t.Fatalf("expected completion %s, got %v", expected, suggestions)
				}
			}
		})
	}
}

// setupTestRepo creates a bare git repo as clone source in a temp directory
// and returns its path along with known commit hashes for testing.
func setupTestRepo(t *testing.T) (repoUrl string, headCommit, olderCommit string) {
	t.Helper()

	// Use the existing testdata repo as source. It is a leftover clone of the git
	// test fixture, so it may be missing or empty on a fresh checkout.
	testdataDir := filepath.Join("..", "internal", "git", "testdata")
	if _, err := os.Stat(filepath.Join(testdataDir, ".git")); err != nil {
		t.Skip("git testdata repo not available")
	}

	// Create a bare clone as the "remote" source for test clones.
	bareDir := filepath.Join(t.TempDir(), "source.git")
	cmd := exec.Command("git", "clone", "--bare", testdataDir, bareDir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to create bare test repo: %v\n%s", err, output)
	}

	// Resolve two commits: HEAD and HEAD~3.
	resolveCommit := func(ref string) string {
		cmd := exec.Command("git", "--git-dir", bareDir, "rev-parse", ref)
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("failed to resolve %s: %v", ref, err)
		}
		return string(output[:40])
	}

	headCommit = resolveCommit("HEAD")
	olderCommit = resolveCommit("HEAD~3")
	return bareDir, headCommit, olderCommit
}

func TestDeploy_Clone_ExistingRepo_ResetsToResolvedCommit(t *testing.T) {
	dirs.RemoveAllForTest()
	defer refs.StoreResolvedCommits(nil)
	celer := newTestCeler(t, "", testProject)

	repoUrl, headCommit, olderCommit := setupTestRepo(t)

	// Clone the repo first so it already exists in RepoDir.
	repoDir := filepath.Join(t.TempDir(), "src")
	if err := git.NewClone(repoUrl, "master", repoDir).IgnoreSubmodule(true).Clone("[test]", "test@1.0"); err != nil {
		t.Fatalf("initial clone failed: %v", err)
	}

	// Verify we're at HEAD.
	currentCommit, err := git.GetCommitHash(repoDir)
	if err != nil {
		t.Fatalf("failed to get current commit: %v", err)
	}
	if currentCommit != headCommit {
		t.Fatalf("expected initial commit %s, got %s", headCommit, currentCommit)
	}

	// Store a resolved commit that is different from HEAD (simulating deploy resolution).
	refs.StoreResolvedCommits(map[string]string{
		"test@1.0": olderCommit,
	})

	// Call Clone with the existing repo — it should check out the resolved commit.
	config := buildsystems.BuildConfig{
		Ctx: celer,
		PortConfig: buildsystems.PortConfig{
			LibName:    "test",
			LibVersion: "1.0",
			RepoDir:    repoDir,
		},
	}

	if err := config.Clone(repoUrl, "master", "", 0); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	// Verify HEAD is now at the resolved commit.
	currentCommit, err = git.GetCommitHash(repoDir)
	if err != nil {
		t.Fatalf("failed to get commit after Clone: %v", err)
	}
	if currentCommit != olderCommit {
		t.Fatalf("expected resolved commit %s, got %s", olderCommit, currentCommit)
	}
}

func TestDeploy_Clone_ExistingRepo_DirtyPreserved(t *testing.T) {
	dirs.RemoveAllForTest()
	defer refs.StoreResolvedCommits(nil)
	celer := newTestCeler(t, "", testProject)

	repoUrl, headCommit, olderCommit := setupTestRepo(t)

	repoDir := filepath.Join(t.TempDir(), "src")
	if err := git.NewClone(repoUrl, "master", repoDir).IgnoreSubmodule(true).Clone("[test]", "test@1.0"); err != nil {
		t.Fatalf("initial clone failed: %v", err)
	}

	// Leave a local modification that must survive the clone step.
	localFile := filepath.Join(repoDir, "local-change.txt")
	if err := os.WriteFile(localFile, []byte("keep me"), 0o644); err != nil {
		t.Fatalf("failed to create local change: %v", err)
	}

	refs.StoreResolvedCommits(map[string]string{
		"test@1.0": olderCommit,
	})

	config := buildsystems.BuildConfig{
		Ctx: celer,
		PortConfig: buildsystems.PortConfig{
			LibName:    "test",
			LibVersion: "1.0",
			RepoDir:    repoDir,
		},
	}

	if err := config.Clone(repoUrl, "master", "", 0); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	// The dirty repo must not be reset or cleaned.
	currentCommit, err := git.GetCommitHash(repoDir)
	if err != nil {
		t.Fatalf("failed to get commit after Clone: %v", err)
	}
	if currentCommit != headCommit {
		t.Fatalf("expected dirty repo to stay at %s, got %s", headCommit, currentCommit)
	}
	if _, err := os.Stat(localFile); err != nil {
		t.Fatalf("expected local change to be preserved: %v", err)
	}
}

func TestDeploy_Clone_PartialRepo_Refetches(t *testing.T) {
	dirs.RemoveAllForTest()
	celer := newTestCeler(t, "", testProject)

	repoUrl, headCommit, _ := setupTestRepo(t)

	repoDir := filepath.Join(t.TempDir(), "src")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), os.ModePerm); err != nil {
		t.Fatalf("failed to create partial repo dir: %v", err)
	}

	config := buildsystems.BuildConfig{
		Ctx: celer,
		PortConfig: buildsystems.PortConfig{
			LibName:    "partial",
			LibVersion: "1.0",
			RepoDir:    repoDir,
		},
	}

	if err := config.Clone(repoUrl, "master", "", 0); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	currentCommit, err := git.GetCommitHash(repoDir)
	if err != nil {
		t.Fatalf("partial repo was not fetched again: %v", err)
	}
	if currentCommit != headCommit {
		t.Fatalf("expected fetched commit %s, got %s", headCommit, currentCommit)
	}
}

func TestDeploy_Clone_ExistingRepo_NoResolvedCommit_NoReset(t *testing.T) {
	dirs.RemoveAllForTest()
	defer refs.StoreResolvedCommits(nil)
	celer := newTestCeler(t, "", testProject)

	repoUrl, headCommit, _ := setupTestRepo(t)

	// Clone the repo first.
	repoDir := filepath.Join(t.TempDir(), "src")
	if err := git.NewClone(repoUrl, "master", repoDir).IgnoreSubmodule(true).Clone("[test]", "test@1.0"); err != nil {
		t.Fatalf("initial clone failed: %v", err)
	}

	// No resolved commit stored — Clone should return without resetting.
	refs.StoreResolvedCommits(nil)

	config := buildsystems.BuildConfig{
		Ctx: celer,
		PortConfig: buildsystems.PortConfig{
			LibName:    "test",
			LibVersion: "1.0",
			RepoDir:    repoDir,
		},
	}

	if err := config.Clone(repoUrl, "master", "", 0); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	// Verify HEAD is unchanged.
	currentCommit, err := git.GetCommitHash(repoDir)
	if err != nil {
		t.Fatalf("failed to get commit after Clone: %v", err)
	}
	if currentCommit != headCommit {
		t.Fatalf("expected unchanged commit %s, got %s", headCommit, currentCommit)
	}
}

func TestDeploy_Clone_FreshClone_ResetsToResolvedCommit(t *testing.T) {
	dirs.RemoveAllForTest()
	defer refs.StoreResolvedCommits(nil)
	celer := newTestCeler(t, "", testProject)

	repoUrl, _, olderCommit := setupTestRepo(t)

	// Store resolved commit before cloning.
	refs.StoreResolvedCommits(map[string]string{
		"test@1.0": olderCommit,
	})

	// RepoDir does not exist — this is a fresh clone.
	repoDir := filepath.Join(t.TempDir(), "new-src")

	cfg := buildsystems.BuildConfig{
		Ctx: celer,
		PortConfig: buildsystems.PortConfig{
			LibName:    "test",
			LibVersion: "1.0",
			RepoDir:    repoDir,
		},
	}

	if err := cfg.Clone(repoUrl, "master", "", 0); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	// Verify HEAD is at the resolved commit, not the branch HEAD.
	currentCommit, err := git.GetCommitHash(repoDir)
	if err != nil {
		t.Fatalf("failed to get commit after Clone: %v", err)
	}
	if currentCommit != olderCommit {
		t.Fatalf("expected resolved commit %s, got %s", olderCommit, currentCommit)
	}

	// Verify the branch name is preserved (not detached HEAD).
	branch, err := git.GetCurrentBranch(repoDir)
	if err != nil {
		t.Fatalf("failed to get current branch: %v", err)
	}
	if branch != "master" {
		t.Fatalf("expected branch 'master', got %q (detached HEAD)", branch)
	}
}

func TestDeploy_Clone_FreshClone_NoResolvedCommit_StaysOnBranch(t *testing.T) {
	dirs.RemoveAllForTest()
	defer refs.StoreResolvedCommits(nil)
	celer := newTestCeler(t, "", testProject)

	repoUrl, headCommit, _ := setupTestRepo(t)

	// No resolved commit stored.
	refs.StoreResolvedCommits(nil)

	repoDir := filepath.Join(t.TempDir(), "new-src")

	cfg := buildsystems.BuildConfig{
		Ctx: celer,
		PortConfig: buildsystems.PortConfig{
			LibName:    "test",
			LibVersion: "1.0",
			RepoDir:    repoDir,
		},
	}

	if err := cfg.Clone(repoUrl, "master", "", 0); err != nil {
		t.Fatalf("Clone failed: %v", err)
	}

	// Verify HEAD is at the branch tip.
	currentCommit, err := git.GetCommitHash(repoDir)
	if err != nil {
		t.Fatalf("failed to get commit after Clone: %v", err)
	}
	if currentCommit != headCommit {
		t.Fatalf("expected branch HEAD commit %s, got %s", headCommit, currentCommit)
	}

	// Verify the branch name is preserved.
	branch, err := git.GetCurrentBranch(repoDir)
	if err != nil {
		t.Fatalf("failed to get current branch: %v", err)
	}
	if branch != "master" {
		t.Fatalf("expected branch 'master', got %q", branch)
	}
}

func TestDeployCmd_Success(t *testing.T) {
	platform := buildTestPlatform()
	project := testProjectName

	celer := newTestCeler(t, platform, configs.Project{
		Name:  project,
		Ports: []string{"x264@stable"},
	})

	configBuildType := &configureCmd{}
	if _, err := runCommand(t, configBuildType.Command(celer), "--build-type=Release"); err != nil {
		t.Fatal(err)
	}
	configPlatform := &configureCmd{}
	if _, err := runCommand(t, configPlatform.Command(celer), "--platform="+platform); err != nil {
		t.Fatal(err)
	}
	configProject := &configureCmd{}
	if _, err := runCommand(t, configProject.Command(celer), "--project="+project); err != nil {
		t.Fatal(err)
	}

	// Snapshot file lives under the workspace so it's covered by t.Cleanup
	// when the test removes the workspace state next run.
	snapshotPath := filepath.Join(t.TempDir(), "deploy-e2e.md")

	cmd := &deployCmd{}
	stderr, err := runCommand(t, cmd.Command(celer),
		"--force",
		"--snapshot="+snapshotPath,
	)
	if err != nil {
		// stderr carries the real cause (logger.PrintError pipes the message
		// there, returns ErrSilent). Print it so transient git/network
		// failures are debuggable without re-running.
		t.Fatalf("deploy should succeed for project %s: %v\nstderr:\n%s", project, err, stderr)
	}

	// Successful deploy must produce x264's buildtree (the project has only
	// x264@stable in its ports list).
	buildDir := fmt.Sprintf("%s/x264@stable/%s-%s-%s",
		dirs.BuildtreesDir, platform, project, celer.BuildType())
	if !fileio.PathExists(buildDir) {
		t.Fatalf("x264@stable build dir should exist after deploy: %s", buildDir)
	}

	// `--snapshot` must export a markdown file at the given path.
	if !fileio.PathExists(snapshotPath) {
		t.Fatalf("snapshot file should exist at %s", snapshotPath)
	}

	// `resolveAllRefs` always writes a deployment markdown under
	// installed/celer/deployments regardless of --snapshot.
	deploymentsDir := filepath.Join(dirs.InstalledDir, "infos", "deployments")
	if !fileio.PathExists(deploymentsDir) {
		t.Fatalf("deployments dir should exist after deploy: %s", deploymentsDir)
	}
}
