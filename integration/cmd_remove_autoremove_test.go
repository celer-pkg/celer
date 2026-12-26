package integration

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/fileio"
)

func setupWorkspaceForAutoremove(t *testing.T) (*configs.Celer, string, string, string) {
	t.Helper()

	var (
		platform        = buildTestPlatform()
		project         = testProjectName
		portNameVersion = "sqlite3@3.49.0"
	)

	celer := newTestCeler(t, platform, configs.Project{
		Name:  project,
		Ports: []string{"gflags@2.2.2", "x264@stable"},
	})
	if _, err := runCommand(t, (&configureCmd{}).Command(celer), "--build-type=Release"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCommand(t, (&configureCmd{}).Command(celer), "--platform="+platform); err != nil {
		t.Fatal(err)
	}
	if _, err := runCommand(t, (&configureCmd{}).Command(celer), "--project="+project); err != nil {
		t.Fatal(err)
	}

	return celer, platform, project, portNameVersion
}

func TestAutoRemove_With_Purge(t *testing.T) {
	celer, platform, project, portNameVersion := setupWorkspaceForAutoremove(t)

	var (
		buildType  = celer.BuildType()
		packageDir = filepath.Join(dirs.PackagesDir, platform, project, buildType, portNameVersion)
		buildDir   = fmt.Sprintf("%s/%s/%s-%s-%s", dirs.BuildtreesDir, portNameVersion, platform, project, buildType)
	)

	// Install sqlite3 from source so there is something for autoremove to
	// scan (and so we can assert the package dir is removed afterwards).
	var port configs.Port
	if err := port.Init(celer, portNameVersion); err != nil {
		t.Fatal(err)
	}
	options := configs.InstallOptions{Prefer: configs.PreferSource}
	if _, err := port.Install(options); err != nil {
		t.Fatal(err)
	}

	// Run `celer remove --autoremove --purge` exactly as a user would.
	cmd := &removeCmd{}
	if _, err := runCommand(t, cmd.Command(celer), "--autoremove", "--purge"); err != nil {
		t.Fatal(err)
	}

	if fileio.PathExists(packageDir) {
		t.Fatal("sqlite3 package should be removed.")
	}

	if !fileio.PathExists(buildDir) {
		t.Fatal("sqlite3 build cache should be exists.")
	}
}

func TestAutoRemove_With_BuildCache(t *testing.T) {
	celer, platform, project, portNameVersion := setupWorkspaceForAutoremove(t)

	var (
		buildType  = celer.BuildType()
		packageDir = filepath.Join(dirs.PackagesDir, platform, project, buildType, portNameVersion)
		buildDir   = fmt.Sprintf("%s/%s/%s-%s-%s", dirs.BuildtreesDir, portNameVersion, platform, project, buildType)
	)

	var port configs.Port
	if err := port.Init(celer, portNameVersion); err != nil {
		t.Fatal(err)
	}

	options := configs.InstallOptions{Prefer: configs.PreferSource}
	if _, err := port.Install(options); err != nil {
		t.Fatal(err)
	}

	// First run: `celer remove --autoremove --build-cache` — buildtrees gone,
	// package kept.
	cmd1 := &removeCmd{}
	if _, err := runCommand(t, cmd1.Command(celer), "--autoremove", "--build-cache"); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		removeOptions := configs.RemoveOptions{
			Purge:      true,
			Recursive:  true,
			BuildCache: true,
		}
		if err := port.Remove(removeOptions); err != nil {
			t.Fatal(err)
		}
	})

	if !fileio.PathExists(packageDir) {
		t.Fatal("sqlite3 package should not be removed.")
	}

	if fileio.PathExists(buildDir) {
		t.Fatal("sqlite3 build cache should be removed.")
	}

	// Second run: `celer remove --autoremove --purge` — even if trace/meta were
	// removed in the previous run, the package dir should still be removable.
	cmd2 := &removeCmd{}
	if _, err := runCommand(t, cmd2.Command(celer), "--autoremove", "--purge"); err != nil {
		t.Fatal(err)
	}

	if fileio.PathExists(packageDir) {
		t.Fatal("sqlite3 package should be removed by second autoremove with purge.")
	}
}
