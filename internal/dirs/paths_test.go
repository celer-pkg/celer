package dirs

import (
	"path/filepath"
	"testing"
)

func TestGetPortDir(t *testing.T) {
	tmpWorkspace(t)

	cases := []struct {
		name    string
		port    string
		version string
		want    string
	}{
		{"number group name", "3fd", "2.8.0", filepath.Join(PortsDir, "3", "3fd", "2.8.0")},
		{"lowercase name", "glog", "0.6.0", filepath.Join(PortsDir, "g", "glog", "0.6.0")},
		{"uppercase first letter", "GLog", "1.0", filepath.Join(PortsDir, "g", "GLog", "1.0")},
		{"unicode first letter", "Éclair", "1.0", filepath.Join(PortsDir, "é", "Éclair", "1.0")},
		{"empty name", "", "1.0", ""},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := GetPortDir(test.port, test.version); got != test.want {
				t.Fatalf("GetPortDir(%q, %q) = %q, want %q", test.port, test.version, got, test.want)
			}
		})
	}
}

func TestGetPortPath(t *testing.T) {
	tmpWorkspace(t)

	cases := []struct {
		name    string
		port    string
		version string
		want    string
	}{
		{"number group name", "3fd", "2.8.0", filepath.Join(PortsDir, "3", "3fd", "2.8.0", "port.toml")},
		{"lowercase name", "glog", "0.6.0", filepath.Join(PortsDir, "g", "glog", "0.6.0", "port.toml")},
		{"uppercase first letter", "GLog", "1.0", filepath.Join(PortsDir, "g", "GLog", "1.0", "port.toml")},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := GetPortPath(test.port, test.version); got != test.want {
				t.Fatalf("GetPortPath(%q, %q) = %q, want %q", test.port, test.version, got, test.want)
			}
		})
	}
}

func TestGetProjectDir(t *testing.T) {
	tmpWorkspace(t)

	const project = "myproject"
	want := filepath.Join(ConfProjectsDir, project)
	if got := GetProjectDir(project); got != want {
		t.Fatalf("GetProjectDir(%q) = %q, want %q", project, got, want)
	}
}

func TestGetProjectPath(t *testing.T) {
	tmpWorkspace(t)

	const project = "myproject"
	want := filepath.Join(ConfProjectsDir, project, "project.toml")
	if got := GetProjectPath(project); got != want {
		t.Fatalf("GetProjectPath(%q) = %q, want %q", project, got, want)
	}
}

func TestParentDir(t *testing.T) {
	root := t.TempDir()
	relative := filepath.Join("a", "b", "c")
	absolute := filepath.Join(root, "a", "b", "c")

	up := func(path string, levels int) string {
		for range levels {
			path = filepath.Dir(path)
		}
		return path
	}
	volumeRoot := up(absolute, 10)

	cases := []struct {
		name   string
		path   string
		levels int
		want   string
	}{
		{"zero levels", relative, 0, relative},
		{"one level", relative, 1, filepath.Join("a", "b")},
		{"two levels", relative, 2, "a"},
		{"past relative depth stays at dot", relative, 10, "."},
		{"absolute levels", absolute, 3, root},
		{"past absolute depth stays at volume root", absolute, 10, volumeRoot},
		{"already at volume root", volumeRoot, 3, volumeRoot},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := ParentDir(test.path, test.levels); got != test.want {
				t.Fatalf("ParentDir(%q, %d) = %q, want %q", test.path, test.levels, got, test.want)
			}
		})
	}
}
