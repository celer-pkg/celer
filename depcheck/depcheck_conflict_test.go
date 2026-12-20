package depcheck

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/celer-pkg/celer/configs"
	"github.com/celer-pkg/celer/internal/dirs"
)

func TestDepCheck_CheckConflict_Conflict(t *testing.T) {
	// Set test workspace dir.
	currentDir, err := os.Getwd()
	checkError(t, err)
	dirs.Init(filepath.Join(currentDir, "testdata/depcheck/conflict"))

	celer := configs.NewCeler()
	checkError(t, celer.Init())

	var project configs.Project
	checkError(t, project.Init(celer, "project_001"))

	depcheck := NewDepCheck()
	var ports []configs.Port
	for _, nameVersion := range project.Ports {
		var port configs.Port
		if err := port.Init(celer, nameVersion); err != nil {
			t.Fatal(err)
		}
		ports = append(ports, port)
	}

	if err := depcheck.CheckConflict(celer, ports...); err != nil {
		t.Log(err.Error())
	} else {
		t.Fatal("conflict should be found here.")
	}
}

func TestDepCheck_CheckConflict_Normal(t *testing.T) {
	// Set test workspace dir.
	currentDir, err := os.Getwd()
	checkError(t, err)
	dirs.Init(filepath.Join(currentDir, "testdata/depcheck/conflict"))

	celer := configs.NewCeler()
	checkError(t, celer.Init())

	var project configs.Project
	checkError(t, project.Init(celer, "project_002"))

	depcheck := NewDepCheck()
	var ports []configs.Port

	for _, nameVersion := range project.Ports {
		var port configs.Port
		if err := port.Init(celer, nameVersion); err != nil {
			t.Fatal(err)
		}
		ports = append(ports, port)
	}

	checkError(t, depcheck.CheckConflict(celer, ports...))
}
