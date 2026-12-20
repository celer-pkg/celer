package depcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/dirs"
)

func TestDepCheck_CheckCircular_Normal(t *testing.T) {
	// Set test workspace dir.
	currentDir, err := os.Getwd()
	checkError(t, err)
	dirs.Init(filepath.Join(currentDir, "testdata/depcheck/circular/normal"))

	celer := configs.NewCeler()
	checkError(t, celer.Init())

	var port configs.Port
	checkError(t, port.Init(celer, "aaa@1.0.0"))

	depcheck := NewDepCheck()
	checkError(t, depcheck.CheckCircular(celer, port))
}

func TestDepCheck_CheckCircular_Dependencies(t *testing.T) {
	// Set test workspace dir.
	currentDir, err := os.Getwd()
	checkError(t, err)
	dirs.Init(filepath.Join(currentDir, "testdata/depcheck/circular/dependencies"))

	celer := configs.NewCeler()
	checkError(t, celer.Init())

	var port configs.Port
	checkError(t, port.Init(celer, "aaa@1.0.0"))

	depcheck := NewDepCheck()
	err = depcheck.CheckCircular(celer, port)
	if err == nil {
		t.Fatal("circular dependency should be found")
	}
	const wantCycle = "aaa@1.0.0 -> bbb@1.0.0 -> ccc@1.0.0 -> aaa@1.0.0"
	if !strings.Contains(err.Error(), wantCycle) {
		t.Fatalf("error %q does not contain cycle %q", err.Error(), wantCycle)
	}
}

func TestDepCheck_CheckCircular_DevDependencies(t *testing.T) {
	// Set test workspace dir.
	currentDir, err := os.Getwd()
	checkError(t, err)
	dirs.Init(filepath.Join(currentDir, "testdata/depcheck/circular/dev_dependencies"))

	celer := configs.NewCeler()
	checkError(t, celer.Init())

	var port configs.Port
	checkError(t, port.Init(celer, "aaa@1.0.0"))

	depcheck := NewDepCheck()
	if err := depcheck.CheckCircular(celer, port); err != nil {
		t.Log(err.Error())
	} else {
		t.Fatalf("circular should be found.")
	}
}

func TestDepCheck_CheckCircular_SubgraphCycle(t *testing.T) {
	currentDir, err := os.Getwd()
	checkError(t, err)
	dirs.Init(filepath.Join(currentDir, "testdata/depcheck/circular/subgraph_cycle"))

	celer := configs.NewCeler()
	checkError(t, celer.Init())

	var port configs.Port
	checkError(t, port.Init(celer, "aaa@1.0.0"))

	depcheck := NewDepCheck()
	err = depcheck.CheckCircular(celer, port)
	if err == nil {
		t.Fatal("circular dependency in subgraph should be found")
	}
	const wantCycle = "bbb@1.0.0 -> ccc@1.0.0 -> bbb@1.0.0"
	if !strings.Contains(err.Error(), wantCycle) {
		t.Fatalf("error %q does not contain cycle %q", err.Error(), wantCycle)
	}
}

func TestDepCheck_CheckCircular_SharedDependency(t *testing.T) {
	currentDir, err := os.Getwd()
	checkError(t, err)
	dirs.Init(filepath.Join(currentDir, "testdata/depcheck/circular/shared_dependency"))

	celer := configs.NewCeler()
	checkError(t, celer.Init())

	var port configs.Port
	checkError(t, port.Init(celer, "aaa@1.0.0"))

	depcheck := NewDepCheck()
	if err := depcheck.CheckCircular(celer, port); err != nil {
		t.Fatalf("shared dependency should not be reported as a cycle: %v", err)
	}
}
