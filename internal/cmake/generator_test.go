package cmake

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "celer-gen-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), os.ModePerm); err != nil {
		t.Fatal(err)
	}
}

// ========== Helpers ==========

func assertFileExists(t *testing.T, path string) {
	t.Helper()
	if info, err := os.Stat(path); err != nil {
		t.Fatalf("file %s should exist: %v", path, err)
	} else if info.IsDir() {
		t.Fatalf("%s is a directory, expected a file", path)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// ========== AutoDetectConfig ==========

func TestAutoDetectConfig(t *testing.T) {
	dir := tempDir(t)

	// Create lib/ with some library files.
	libDir := filepath.Join(dir, "lib")
	writeFile(t, filepath.Join(libDir, "libfoo.a"), "")
	writeFile(t, filepath.Join(libDir, "libfoo.so"), "")
	writeFile(t, filepath.Join(libDir, "libfoo.so.1"), "")
	writeFile(t, filepath.Join(libDir, "libfoo.so.1.0.0"), "")
	writeFile(t, filepath.Join(libDir, "libfoo.lib"), "")
	writeFile(t, filepath.Join(libDir, "libfoo.dylib"), "")

	// Non-library files and subdirectories must be ignored.
	writeFile(t, filepath.Join(libDir, "foo.dll"), "")
	writeFile(t, filepath.Join(libDir, "nested", "ignored.txt"), "")

	cfg := AutoDetectConfig(dir)
	if cfg == nil {
		t.Fatal("expected non-nil config")
	}

	want := []string{
		"libfoo.a",
		"libfoo.dylib",
		"libfoo.lib",
		"libfoo.so",
		"libfoo.so.1",
		"libfoo.so.1.0.0",
	}
	if !slices.Equal(cfg.Filenames, want) {
		t.Fatalf("AutoDetectConfig().Filenames = %v, want %v", cfg.Filenames, want)
	}
}

func TestAutoDetectConfig_NoLibs(t *testing.T) {
	dir := tempDir(t)
	cfg := AutoDetectConfig(dir)
	if cfg != nil {
		t.Fatal("expected nil config when no lib directory")
	}
}

func TestAutoDetectConfig_EmptyLib(t *testing.T) {
	dir := tempDir(t)
	writeFile(t, filepath.Join(dir, "lib", "readme.txt"), "")
	cfg := AutoDetectConfig(dir)
	if cfg != nil {
		t.Fatal("expected nil config when lib dir has no library files")
	}
}

func TestAutoDetectConfig_OnlyBinIgnored(t *testing.T) {
	dir := tempDir(t)
	writeFile(t, filepath.Join(dir, "bin", "foo.dll"), "")
	writeFile(t, filepath.Join(dir, "bin", "foo.exe"), "")
	cfg := AutoDetectConfig(dir)
	if cfg != nil {
		t.Fatal("expected nil config when only bin/ exists")
	}
}

// ========== GenerateCMakeLists: single target, auto-detect ==========

func TestGenerateCMakeLists_Single_AutoDetect(t *testing.T) {
	dir := tempDir(t)

	// Simulate an installed package: lib/ with some library files.
	writeFile(t, filepath.Join(dir, "lib", "libfoo.a"), "")
	writeFile(t, filepath.Join(dir, "lib", "libfoo.so.1.0"), "")

	cfg := AutoDetectConfig(dir)
	if cfg == nil {
		t.Fatal("expected non-nil config from auto-detect")
	}

	if err := cfg.GenerateCMakeLists(dir, "foo", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	// Verify generated files exist.
	assertFileExists(t, filepath.Join(dir, "CMakeLists.txt"))
	assertFileExists(t, filepath.Join(dir, "cmake", "Config.cmake.in"))

	// CMakeLists.txt should contain the auto-detected filenames.
	content := readFile(t, filepath.Join(dir, "CMakeLists.txt"))
	if !strings.Contains(content, "libfoo.a") || !strings.Contains(content, "libfoo.so.1.0") {
		t.Fatalf("CMakeLists.txt should contain auto-detected filenames, got:\n%s", content)
	}
	if !strings.Contains(content, "foo::${PROJECT_NAME}") {
		t.Fatalf("CMakeLists.txt should contain namespace alias, got:\n%s", content)
	}
}

// ========== GenerateCMakeLists: single target, explicit filenames ==========

func TestGenerateCMakeLists_Single_ExplicitFilenames(t *testing.T) {
	dir := tempDir(t)

	cfg := &TargetConfig{Filenames: []string{"libbar.a", "libbar.so"}}
	if err := cfg.GenerateCMakeLists(dir, "bar", "2.1.0"); err != nil {
		t.Fatal(err)
	}

	content := readFile(t, filepath.Join(dir, "CMakeLists.txt"))
	if !strings.Contains(content, "libbar.a") || !strings.Contains(content, "libbar.so") {
		t.Fatalf("CMakeLists.txt should contain explicit filenames, got:\n%s", content)
	}
	if !strings.Contains(content, "bar::${PROJECT_NAME}") {
		t.Fatalf("CMakeLists.txt should contain namespace alias, got:\n%s", content)
	}
}

func TestGenerateCMakeLists_Single_Filename(t *testing.T) {
	dir := tempDir(t)

	cfg := &TargetConfig{Filename: "libfoo.a"} // legacy single field
	if err := cfg.GenerateCMakeLists(dir, "foo", "0.5"); err != nil {
		t.Fatal(err)
	}

	content := readFile(t, filepath.Join(dir, "CMakeLists.txt"))
	if !strings.Contains(content, "libfoo.a") {
		t.Fatalf("CMakeLists.txt should contain filename, got:\n%s", content)
	}
}

// ========== GenerateCMakeLists: components ==========

func TestGenerateCMakeLists_Components(t *testing.T) {
	dir := tempDir(t)

	cfg := &TargetConfig{
		Components: []component{
			{Component: "core", Filename: "libcore.a", Dependencies: nil},
			{Component: "extra", Filename: "libextra.so", Dependencies: []string{"core"}},
		},
	}

	if err := cfg.GenerateCMakeLists(dir, "mylib", "3.0.0"); err != nil {
		t.Fatal(err)
	}

	content := readFile(t, filepath.Join(dir, "CMakeLists.txt"))
	if !strings.Contains(content, `${PROJECT_NAME}::core`) {
		t.Fatalf("should contain ${PROJECT_NAME}::core alias, got:\n%s", content)
	}
	if !strings.Contains(content, "libcore.a") {
		t.Fatalf("should reference libcore.a, got:\n%s", content)
	}
}

// ========== ReadCMakeConfig ==========

func TestReadCMakeConfig_Linux(t *testing.T) {
	dir := tempDir(t)

	writeFile(t, filepath.Join(dir, "cmake_config.toml"), `
namespace = "testns"

[linux]
filename = "libtest.a"

[windows]
filename = "test.lib"
`)

	cfg, err := ReadCMakeConfig(filepath.Join(dir, "cmake_config.toml"), "linux")
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Filename != "libtest.a" {
		t.Fatalf("expected libtest.a, got %s", cfg.Filename)
	}
	if cfg.libInfo.GetNamespace() != "testns" {
		t.Fatalf("expected namespace testns, got %s", cfg.libInfo.GetNamespace())
	}
}

func TestReadCMakeConfig_Windows(t *testing.T) {
	dir := tempDir(t)

	writeFile(t, filepath.Join(dir, "cmake_config.toml"), `
[linux]
filename = "libtest.a"

[windows]
filename = "test.lib"
`)

	cfg, err := ReadCMakeConfig(filepath.Join(dir, "cmake_config.toml"), "windows")
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Filename != "test.lib" {
		t.Fatalf("expected test.lib, got %s", cfg.Filename)
	}
}

func TestGenerateCMakeLists_UsesConfigNamespace(t *testing.T) {
	dir := tempDir(t)
	configPath := filepath.Join(dir, "cmake_config.toml")
	writeFile(t, configPath, `
namespace = "testns"

[linux]
filename = "libfoo.a"
`)

	cfg, err := ReadCMakeConfig(configPath, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.GenerateCMakeLists(dir, "foo", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	content := readFile(t, filepath.Join(dir, "CMakeLists.txt"))
	if !strings.Contains(content, "add_library(testns::${PROJECT_NAME} ALIAS ${PROJECT_NAME})") {
		t.Fatalf("CMakeLists.txt should use configured namespace, got:\n%s", content)
	}
}

func TestGenerateCMakeLists_InvalidVersionDefaults(t *testing.T) {
	tests := []struct {
		name    string
		version string
	}{
		{"empty", ""},
		{"invalid", "not-a-version"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := tempDir(t)
			cfg := &TargetConfig{Filename: "libfoo.a"}
			if err := cfg.GenerateCMakeLists(dir, "foo", test.version); err != nil {
				t.Fatal(err)
			}

			content := readFile(t, filepath.Join(dir, "CMakeLists.txt"))
			if !strings.Contains(content, "project(foo VERSION 0.0.1 LANGUAGES C CXX)") {
				t.Fatalf("CMakeLists.txt should default to version 0.0.1, got:\n%s", content)
			}
		})
	}
}

func TestGenerateCMakeLists_Errors(t *testing.T) {
	cfg := &TargetConfig{Filename: "libfoo.a"}

	t.Run("mkdir", func(t *testing.T) {
		repo := filepath.Join(t.TempDir(), "not-a-dir")
		writeFile(t, repo, "")
		if err := cfg.GenerateCMakeLists(repo, "foo", "1.0.0"); err == nil {
			t.Fatal("GenerateCMakeLists() err=nil, want mkdir error")
		}
	})

	t.Run("write Config.cmake.in", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, "cmake", "Config.cmake.in"), os.ModePerm); err != nil {
			t.Fatal(err)
		}
		if err := cfg.GenerateCMakeLists(repo, "foo", "1.0.0"); err == nil {
			t.Fatal("GenerateCMakeLists() err=nil, want Config.cmake.in write error")
		}
	})

	t.Run("write CMakeLists.txt", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, "CMakeLists.txt"), os.ModePerm); err != nil {
			t.Fatal(err)
		}
		if err := cfg.GenerateCMakeLists(repo, "foo", "1.0.0"); err == nil {
			t.Fatal("GenerateCMakeLists() err=nil, want CMakeLists.txt write error")
		}
	})
}

func TestIsValidVersionFormat(t *testing.T) {
	cfg := &TargetConfig{}
	tests := []struct {
		version string
		want    bool
	}{
		{"1", true},
		{"1.2", true},
		{"1.2.3", true},
		{"1.2.3.4", true},
		{"1.0.0-alpha1", true},
		{"2.0+beta", true},
		{"1.2.3-rc.1", true},
		{"", false},
		{"abc", false},
		{"v1.0", false},
		{"1.", false},
		{".1", false},
		{"1.0-", false},
		{"1.2.3_beta", false},
	}

	for _, tt := range tests {
		if got := cfg.isValidVersionFormat(tt.version); got != tt.want {
			t.Errorf("isValidVersionFormat(%q) = %v, want %v", tt.version, got, tt.want)
		}
	}
}

func TestReadCMakeConfig_Errors(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		_, err := ReadCMakeConfig(filepath.Join(t.TempDir(), "missing.toml"), "linux")
		if err == nil {
			t.Fatal("ReadCMakeConfig() err=nil, want file open error")
		}
	})

	t.Run("invalid toml", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "cmake_config.toml")
		writeFile(t, path, "invalid = [")
		_, err := ReadCMakeConfig(path, "linux")
		if err == nil {
			t.Fatal("ReadCMakeConfig() err=nil, want toml unmarshal error")
		}
	})

	t.Run("unknown system", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "cmake_config.toml")
		writeFile(t, path, `
[linux]
filename = "libfoo.a"
`)
		_, err := ReadCMakeConfig(path, "darwin")
		if err == nil || !strings.Contains(err.Error(), "unknown config refer: darwin") {
			t.Fatalf("ReadCMakeConfig() err=%v, want unknown system error", err)
		}
	})
}

func TestReadCMakeConfig_Components(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cmake_config.toml")
	writeFile(t, path, `
namespace = "testns"

[linux]
[[linux.components]]
component = "core"
filename = "libcore.a"
dependencies = ["dep1", "dep2"]
`)

	cfg, err := ReadCMakeConfig(path, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Components) != 1 {
		t.Fatalf("len(Components) = %d, want 1", len(cfg.Components))
	}

	got := cfg.Components[0]
	if got.Component != "core" || got.Filename != "libcore.a" ||
		!slices.Equal(got.Dependencies, []string{"dep1", "dep2"}) {
		t.Fatalf("Components[0] = %+v", got)
	}
}
