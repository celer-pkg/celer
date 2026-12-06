//go:build darwin || netbsd || freebsd || openbsd || dragonfly || linux

package configs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/buildsystems"
	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/env"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
)

var supportedToolchains = []string{
	"gcc", "clang", "clang-cl", "qcc",
}

func (t *Toolchain) Validate() error {
	// Validate toolchain download url.
	if t.Url == "" {
		return fmt.Errorf("toolchain.url would be http url or local file url, but it's empty")
	}
	if t.Url == "file:////usr/bin" {
		t.displayName = t.Name
	} else {
		t.displayName = fileio.Base(t.Url)
	}

	// Validate toolchain.sha256.
	if !strings.HasPrefix(t.Url, "file:///") && t.SHA256 == "" {
		return fmt.Errorf("toolchain.sha256 is empty, it's required for verification and caching")
	}

	// Validate toolchain.name.
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("toolchain.name is empty")
	}
	t.Name = strings.ToLower(t.Name)

	if !slices.Contains(supportedToolchains, t.Name) {
		return fmt.Errorf("toolchain.name should be %s", strings.Join(supportedToolchains, ", "))
	}

	// Validate toolchain.system_name.
	if strings.TrimSpace(t.SystemName) == "" {
		return fmt.Errorf("toolchain.system_name is empty")
	}
	t.SystemName = strings.ToLower(t.SystemName)

	// Validate toolchain.system_version.
	if strings.EqualFold(t.SystemName, "android") && t.SystemVersion == "" {
		return fmt.Errorf("toolchain.system_version is not specified for android")
	}

	// Validate toolchain.system_processor.
	if strings.TrimSpace(t.SystemProcessor) == "" {
		return fmt.Errorf("toolchain.system_processor is empty")
	}

	// Validate toolchain.crosstool_prefix path and convert to absolute path.
	if strings.TrimSpace(t.CrosstoolPrefix) == "" {
		return fmt.Errorf("toolchain.crosstool_prefix should be like 'x86_64-linux-gnu-', but it's empty")
	}

	// Validate toolchain.c_standard.
	if strings.TrimSpace(t.CStandard) != "" && !slices.Contains(buildsystems.CStandards, t.CStandard) {
		return fmt.Errorf("toolchain.c_standard should be one of %s", strings.Join(buildsystems.CStandards, ", "))
	}

	// Validate toolchain.cxx_standard.
	if strings.TrimSpace(t.CXXStandard) != "" && !slices.Contains(buildsystems.CXXStandards, t.CXXStandard) {
		return fmt.Errorf("toolchain.cxx_standard should be one of %s", strings.Join(buildsystems.CXXStandards, ", "))
	}

	// Validate toolchain.host.
	if strings.TrimSpace(t.Host) == "" {
		return fmt.Errorf("toolchain.host should be like 'x86_64-linux-gnu', but it's empty")
	}

	// Validate toolchain.cc.
	if strings.TrimSpace(t.CC) == "" {
		return fmt.Errorf("toolchain.cc is empty")
	}

	// Validate toolchain.cxx.
	if strings.TrimSpace(t.CXX) == "" {
		return fmt.Errorf("toolchain.cxx is empty")
	}

	toolsDir := filepath.Join(t.ctx.Downloads(), "tools")

	switch {
	// Web resource file would be extracted to specified path, so path can not be empty.
	case strings.HasPrefix(t.Url, "http"), strings.HasPrefix(t.Url, "ftp"):
		if t.Path == "" {
			return fmt.Errorf("toolchain.path is empty")
		}

		firstSection, _, _ := strings.Cut(filepath.ToSlash(t.Path), "/")
		t.rootDir = filepath.Join(toolsDir, firstSection)
		t.abspath = filepath.Join(toolsDir, t.Path)
		os.Setenv("PATH", env.JoinPaths("PATH", t.abspath))

	case strings.HasPrefix(t.Url, "file:///"):
		localPath := strings.TrimPrefix(t.Url, "file:///")
		state, err := os.Stat(localPath)
		if err != nil {
			return fmt.Errorf("toolchain.url of %s is not exist", t.Url)
		}

		if state.IsDir() {
			t.rootDir = localPath
			if filepath.IsAbs(t.Path) {
				t.abspath = t.Path
			} else {
				t.abspath = filepath.Join(localPath, t.Path)
			}
			os.Setenv("PATH", env.JoinPaths("PATH", t.abspath))
		} else {
			// Even local must be a archive file and path should not be empty.
			if t.Path == "" {
				return fmt.Errorf("toolchain.path is empty")
			}

			// Check if celer supported archive file.
			if !fileio.IsSupportedArchive(localPath) {
				return fmt.Errorf("toolchain.path of %s is not a archive file", t.Url)
			}

			firstSection := strings.Split(filepath.ToSlash(t.Path), "/")[0]
			t.rootDir = filepath.Join(toolsDir, firstSection)
			t.abspath = filepath.Join(toolsDir, t.Path)
			os.Setenv("PATH", env.JoinPaths("PATH", t.abspath))
		}

	default:
		return fmt.Errorf("toolchain.url of %s is not exist", t.Url)
	}

	return t.validateCMakeVars()
}

func (t *Toolchain) CheckAndRepair() error {
	// Default folder name is the first folder name of archive name.
	// but it can be specified by archive name.
	folderName, _, _ := strings.Cut(t.Path, string(filepath.Separator))
	if t.Archive != "" {
		folderName = fileio.Base(t.Archive)
	}

	// Check and repair resource.
	archiveName := expr.If(t.Archive != "", t.Archive, filepath.Base(t.Url))
	toolsDir := filepath.Join(t.ctx.Downloads(), "tools")
	repair := fileio.NewRepair(t.Url, t.ctx.Downloads(), archiveName, folderName, toolsDir, t.SHA256)
	if err := repair.CheckAndRepair(t.ctx); err != nil {
		return err
	}

	return nil
}

// Detect detect local installed gcc.
func (t *Toolchain) Detect(_ string) error {
	var processor, triplet string
	switch runtime.GOARCH {
	case "amd64":
		processor, triplet = "x86_64", "x86_64-linux-gnu"
	case "arm64":
		processor, triplet = "aarch64", "aarch64-linux-gnu"
	case "386":
		processor, triplet = "i686", "i686-linux-gnu"
	default:
		return fmt.Errorf("no local gcc triplet known for architecture %s", runtime.GOARCH)
	}

	t.Url = "file:////usr/bin"
	t.Path = "/usr/bin"
	t.Name = "gcc"
	t.SystemName = "Linux"
	t.SystemProcessor = processor
	t.Host = triplet
	t.CrosstoolPrefix = triplet + "-"
	t.CC = triplet + "-gcc"
	t.CXX = triplet + "-g++"
	t.RANLIB = triplet + "-gcc-ranlib"
	t.AR = triplet + "-gcc-ar"
	t.LD = triplet + "-ld"
	t.NM = triplet + "-nm"
	t.OBJDUMP = triplet + "-objdump"
	t.STRIP = triplet + "-strip"
	t.OBJCOPY = triplet + "-objcopy"

	// The toolchain is the one in /usr/bin, so make sure it is really there.
	cc := filepath.Join(t.Path, t.CC)
	if !fileio.PathExists(cc) || !fileio.IsExecutable(cc) {
		return fmt.Errorf("no local gcc found at '%s', please install it manually", cc)
	}
	if err := t.Validate(); err != nil {
		return err
	}
	if err := t.CheckAndRepair(); err != nil {
		return err
	}

	t.toolchain = toolchains.NewToolchain(t.ctx, t.Name, t.Infos, t.BuildTools, t.BuildFlags)
	return nil
}

// Detect no msvc in linux.
func (w *WindowsKit) Detect(msvc *context.MSVC) error {
	return nil
}
