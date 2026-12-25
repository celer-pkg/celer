package configs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/celer-pkg/celer/buildsystems"
	"github.com/celer-pkg/celer/internal/fileio"
)

func TestInstallFromPackage_MissingMetaIsCacheMiss(t *testing.T) {
	pkgDir := filepath.Join(t.TempDir(), "packages", "demo", "proj", "release", "demo@1.0")
	if err := os.MkdirAll(filepath.Join(pkgDir, "include"), os.ModePerm); err != nil {
		t.Fatalf("failed to create package dir -> %v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "include", "demo.h"), []byte("// demo\n"), 0o644); err != nil {
		t.Fatalf("failed to write package file -> %v", err)
	}

	p := Port{
		Name:       "demo",
		Version:    "1.0",
		ctx:        fakeContext{buildType: "release"},
		PackageDir: pkgDir,
		MatchedConfig: &buildsystems.BuildConfig{
			PortConfig: buildsystems.PortConfig{
				PackageDir: pkgDir,
			},
		},
	}

	installed, err := p.installFromPackage(InstallOptions{})
	if err != nil {
		t.Fatalf("installFromPackage() error = %v, want a cache miss", err)
	}
	if installed {
		t.Fatal("installFromPackage() = installed, want a cache miss")
	}
	if fileio.PathExists(pkgDir) {
		t.Fatalf("incomplete package dir %s should be removed", pkgDir)
	}
}

func TestInstallBinDefaultsToProjectDeliverables(t *testing.T) {
	tests := []struct {
		name  string
		ports []string
		port  string
		want  bool
	}{
		{"project deliverable keeps bin", []string{"app@1.0"}, "app@1.0", true},
		{"third-party dependency drops bin", []string{"app@1.0"}, "llvm@17.0.6", false},
		{"project without ports drops bin", nil, "llvm@17.0.6", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name, version, found := strings.Cut(test.port, "@")
			if !found {
				t.Fatalf("invalid test port %q", test.port)
			}
			port := Port{Name: name, Version: version, ctx: fakeContext{buildType: "release", ports: test.ports}}
			if got := port.isProjectPort(); got != test.want {
				t.Fatalf("isProjectPort() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestRuntimePackageFilesFiltersThirdPartyBin(t *testing.T) {
	libraryDir := filepath.Join("test-platform", "test-project", "release")
	files := []string{
		filepath.Join(libraryDir, "bin", "tool"),
		filepath.Join(libraryDir, "sbin", "daemon"),
		filepath.Join(libraryDir, "lib", "libfoo.so"),
		// A nested "bin" directory is data, not the package's runtime bin dir.
		filepath.Join(libraryDir, "share", "pkg", "bin", "data"),
	}

	tests := []struct {
		name        string
		ports       []string
		port        string
		devDep      bool
		hostDep     bool
		buildSystem string
		wantBins    bool
	}{
		{"third-party dependency drops bin and sbin", []string{"app@1.0"}, "foo@1.0", false, false, "", false},
		{"project deliverable keeps everything", []string{"app@1.0"}, "app@1.0", false, false, "", true},
		{"dev dependency keeps everything", []string{"app@1.0"}, "foo@1.0", true, false, "", true},
		{"host dependency keeps everything", []string{"app@1.0"}, "foo@1.0", true, true, "", true},
		{"python package keeps everything", []string{"app@1.0"}, "foo@1.0", false, false, "python", true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			name, version, found := strings.Cut(test.port, "@")
			if !found {
				t.Fatalf("invalid test port %q", test.port)
			}
			port := Port{
				Name:    name,
				Version: version,
				DevDep:  test.devDep,
				HostDep: test.hostDep,
				ctx:     fakeContext{buildType: "release", ports: test.ports},
				MatchedConfig: &buildsystems.BuildConfig{
					BuildSystem: test.buildSystem,
				},
			}

			wantFiles := files
			if !test.wantBins {
				wantFiles = files[2:]
			}
			got := port.filterRuntimeFiles(files)
			if strings.Join(got, "\n") != strings.Join(wantFiles, "\n") {
				t.Fatalf("filterRuntimeFiles() = %v, want %v", got, wantFiles)
			}
		})
	}
}

func TestInstallPackageFilesNoInstall(t *testing.T) {
	pkgDir := filepath.Join(t.TempDir(), "packages", "demo")
	if err := os.MkdirAll(filepath.Join(pkgDir, "include"), os.ModePerm); err != nil {
		t.Fatalf("failed to create package dir -> %v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "include", "demo.h"), []byte("// demo\n"), 0o644); err != nil {
		t.Fatalf("failed to write package file -> %v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "abc.meta"), []byte("meta"), 0o644); err != nil {
		t.Fatalf("failed to write meta file -> %v", err)
	}

	metaFile := filepath.Join(t.TempDir(), "metas", "demo.meta")
	port := Port{
		Package:    Package{NoInstall: true},
		PackageDir: pkgDir,
		metaFile:   metaFile,
	}

	installedDir := filepath.Join(t.TempDir(), "installed")
	if err := port.installPackageFiles(installedDir, false); err != nil {
		t.Fatalf("installPackageFiles() error = %v", err)
	}

	gotMeta, err := os.ReadFile(metaFile)
	if err != nil {
		t.Fatalf("meta file was not published for no_install port -> %v", err)
	}
	if string(gotMeta) != "meta" {
		t.Fatalf("meta file content = %q, want %q", gotMeta, "meta")
	}
	if fileio.PathExists(filepath.Join(installedDir, "include", "demo.h")) {
		t.Fatal("no_install port must not copy package files into installed dir")
	}

	stagingDir := filepath.Join(t.TempDir(), "staging")
	if err := port.installPackageFiles(stagingDir, true); err != nil {
		t.Fatalf("installPackageFiles(useLinks) error = %v", err)
	}
	if fileio.PathExists(stagingDir) {
		t.Fatal("no_install port must not stage package files")
	}
}

func TestWriteTraceFileNoInstallIsEmpty(t *testing.T) {
	pkgDir := filepath.Join(t.TempDir(), "packages", "demo")
	if err := os.MkdirAll(filepath.Join(pkgDir, "include"), os.ModePerm); err != nil {
		t.Fatalf("failed to create package dir -> %v", err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "include", "demo.h"), []byte("// demo\n"), 0o644); err != nil {
		t.Fatalf("failed to write package file -> %v", err)
	}

	traceFile := filepath.Join(t.TempDir(), "traces", "demo.trace")
	port := Port{
		Name:       "demo",
		Version:    "1.0",
		Package:    Package{NoInstall: true},
		PackageDir: pkgDir,
		traceFile:  traceFile,
		ctx:        fakeContext{buildType: "release"},
		MatchedConfig: &buildsystems.BuildConfig{
			BuildSystem: "cmake",
		},
	}

	if err := port.writeTraceFile("source"); err != nil {
		t.Fatalf("writeTraceFile() error = %v", err)
	}

	data, err := os.ReadFile(traceFile)
	if err != nil {
		t.Fatalf("trace file was not written -> %v", err)
	}
	if len(data) != 0 {
		t.Fatalf("trace file for no_install port = %q, want empty", data)
	}
}

func TestDeployExcludes(t *testing.T) {
	port := Port{Name: "app", Version: "1.0", ctx: fakeContext{ports: []string{"app@1.0"}}}
	if got := port.deployExcludes(); got != nil {
		t.Fatalf("deployExcludes() for a project port = %v, want nil", got)
	}

	port.Name, port.Version = "llvm", "17.0.6"
	if got := strings.Join(port.deployExcludes(), ","); got != "/bin/,/sbin/" {
		t.Fatalf("deployExcludes() for a third-party port = %q, want %q", got, "/bin/,/sbin/")
	}
}
