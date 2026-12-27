package dirs

import (
	"path/filepath"
	"testing"
)

func TestInit(t *testing.T) {
	backupDirs(t)

	root := t.TempDir()
	Init(root)

	tests := []struct {
		name string
		got  string
		want string
	}{
		{"WorkspaceDir", WorkspaceDir, root},
		{"ConfDir", ConfDir, filepath.Join(root, "conf")},
		{"ConfPlatformsDir", ConfPlatformsDir, filepath.Join(root, "conf", "platforms")},
		{"ConfProjectsDir", ConfProjectsDir, filepath.Join(root, "conf", "projects")},
		{"PortsDir", PortsDir, filepath.Join(root, "ports")},
		{"PackagesDir", PackagesDir, filepath.Join(root, "packages")},
		{"InstalledDir", InstalledDir, filepath.Join(root, "installed")},
		{"BuildtreesDir", BuildtreesDir, filepath.Join(root, "buildtrees")},
		{"DownloadsDir", DownloadsDir, filepath.Join(root, "downloads")},
		{"PythonUserBase", PythonUserBase, filepath.Join(root, ".venv")},
		{"TmpDir", TmpDir, filepath.Join(root, "tmp", "celer")},
		{"TestPkgCacheDir", TestPkgCacheDir, filepath.Join(root, "pkg-cache")},
	}

	for _, test := range tests {
		if test.got != test.want {
			t.Errorf("%s = %q, want %q", test.name, test.got, test.want)
		}
	}
}

func TestFindWorkspaceRoot(t *testing.T) {
	check := func(t *testing.T, start, wantDir string, wantFound bool) {
		t.Helper()
		got, found := findWorkspaceRoot(start)
		if got != wantDir || found != wantFound {
			t.Fatalf("findWorkspaceRoot(%q) = (%q, %v), want (%q, %v)",
				start, got, found, wantDir, wantFound)
		}
	}

	for _, marker := range []string{"celer.toml", "conf", "ports"} {
		t.Run(marker, func(t *testing.T) {
			root := t.TempDir()
			markerPath := filepath.Join(root, marker)
			if marker == "celer.toml" {
				mustWriteFile(t, markerPath)
			} else {
				mustMkdirAll(t, markerPath)
			}

			check(t, root, root, true)

			start := filepath.Join(root, "a", "b")
			mustMkdirAll(t, start)
			check(t, start, root, true)
		})
	}

	t.Run("no marker", func(t *testing.T) {
		start := filepath.Join(t.TempDir(), "a", "b")
		mustMkdirAll(t, start)
		check(t, start, start, false)
	})
}
