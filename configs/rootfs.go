package configs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/expr"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/pc"
)

type RootFS struct {
	Url           string   `toml:"url"`               // Download url.
	SHA256        string   `toml:"sha256"`            // SHA256 of the toolchain archive, used for verification and caching.
	Archive       string   `toml:"archive,omitempty"` // Archive can be changed to avoid conflict.
	Path          string   `toml:"path"`              // Runtime path of tool, it's relative path  and would be converted to absolute path later.
	PkgConfigPath []string `toml:"pkg_config_path"`
	IncludeDirs   []string `toml:"include_dirs"`
	LibDirs       []string `toml:"lib_dirs"`

	// Internal fields.
	ctx     context.Context
	abspath string
}

func (r *RootFS) Validate() error {
	// Validate rootfs download url.
	if r.Url == "" {
		return fmt.Errorf("rootfs.url is empty, it's required for downloading and caching")
	}

	// Some rootfs is a part of toolchain, like NDK.
	if r.Url != "_" && r.SHA256 == "" {
		return fmt.Errorf("rootfs.sha256 is empty, it's required for verification and caching")
	}

	// Validate rootfs path and convert to absolute path.
	if r.Path == "" {
		return fmt.Errorf("rootfs.path is empty, it's required for specifying the root filesystem location")
	}

	// Some rootfs is a part of toolchain, like NDK.
	if strings.HasPrefix(r.Path, "${TOOLCHAIN}") {
		r.abspath = r.ctx.ExprVars().Expand(r.Path)
	} else {
		r.abspath = filepath.Join(r.ctx.Downloads(), "tools", r.Path)
	}

	return nil
}

func (r *RootFS) CheckAndRepair() error {
	// Default folder name is the first folder name of archive name，
	// but it can be specified by archive name.
	folderName, _, _ := strings.Cut(r.Path, string(filepath.Separator))
	if r.Archive != "" {
		folderName = fileio.Base(r.Archive)
	}

	// Check and repair resource.
	archiveName := expr.If(r.Archive != "", r.Archive, filepath.Base(r.Url))
	toolsDir := filepath.Join(r.ctx.Downloads(), "tools")
	repair := fileio.NewRepair(r.Url, r.ctx.Downloads(), archiveName, folderName, toolsDir, r.SHA256)
	if err := repair.CheckAndRepair(r.ctx); err != nil {
		return err
	}

	// Fixup rootfs .pc files once after extraction — rewrite absolute
	// prefixes to self-locating ${pcfiledir} paths.
	if err := pc.FixupRootFSPC(r.abspath); err != nil {
		return fmt.Errorf("fixup rootfs pkgconfig -> %w", err)
	}

	// Reconcile a non-usr-merged sysroot into the usr-merge layout.
	if err := fixUsrMerge(r.abspath); err != nil {
		return fmt.Errorf("fixup rootfs usr-merge -> %w", err)
	}

	// Let emulated programs (qemu-user) resolve names through the build machine.
	if err := syncResolvConf(r.abspath); err != nil {
		return fmt.Errorf("fixup rootfs resolv.conf -> %w", err)
	}

	return nil
}

func (r RootFS) GetSHA256() string          { return r.SHA256 }
func (r RootFS) GetAbsDir() string          { return r.abspath }
func (r RootFS) GetPkgConfigPath() []string { return r.PkgConfigPath }
func (r RootFS) GetIncludeDirs() []string   { return r.IncludeDirs }
func (r RootFS) GetLibDirs() []string       { return r.LibDirs }

func (r RootFS) Generate(toolchain *strings.Builder) error {
	var buffer bytes.Buffer

	// SYSROOT section.
	fmt.Fprintf(&buffer, "\n# =============== Cross-compile SYSROOT =============== #\n")
	// Some rootfs may a part of toolchain.
	if strings.HasPrefix(r.Path, "${TOOLCHAIN}") {
		fmt.Fprintf(&buffer, "set(CMAKE_SYSROOT %q)\n", fileio.ToRelPath(r.abspath))
	} else {
		fmt.Fprintf(&buffer, "set(CMAKE_SYSROOT %q)\n", "${WORKSPACE_DIR}/downloads/tools/"+filepath.ToSlash(r.Path))
	}

	// Append --sysroot to compiler flags.
	fmt.Fprintf(&buffer, `string(APPEND CMAKE_C_FLAGS_INIT " --sysroot=${CMAKE_SYSROOT}")`+"\n")
	fmt.Fprintf(&buffer, `string(APPEND CMAKE_CXX_FLAGS_INIT " --sysroot=${CMAKE_SYSROOT}")`+"\n")

	// Include directories section.
	if len(r.IncludeDirs) > 0 {
		for _, incDir := range r.IncludeDirs {
			incPath := filepath.ToSlash(filepath.Join("${CMAKE_SYSROOT}", incDir))
			fmt.Fprintf(&buffer, `string(APPEND CMAKE_C_FLAGS_INIT " -idirafter %s")`+"\n", incPath)
			fmt.Fprintf(&buffer, `string(APPEND CMAKE_CXX_FLAGS_INIT " -idirafter %s")`+"\n", incPath)
		}
	}

	// Linker rpath-link section.
	if len(r.LibDirs) > 0 {
		fmt.Fprintf(&buffer, "\n# Linker needs -L and rpath-link to resolve NEEDED dependencies from sysroot.\n")
		for _, libDir := range r.LibDirs {
			libPath := filepath.Join("${CMAKE_SYSROOT}", libDir)
			libPath = filepath.ToSlash(libPath)
			fmt.Fprintf(&buffer, `foreach(flag_var CMAKE_SHARED_LINKER_FLAGS_INIT CMAKE_MODULE_LINKER_FLAGS_INIT CMAKE_EXE_LINKER_FLAGS_INIT)`+"\n")
			fmt.Fprintf(&buffer, `  string(APPEND ${flag_var} " -L%s")`+"\n", libPath)
			fmt.Fprintf(&buffer, `  string(APPEND ${flag_var} " -Wl,-rpath-link,%s")`+"\n", libPath)
			fmt.Fprintf(&buffer, `endforeach()`+"\n")
		}
	}

	// Write all at once.
	toolchain.WriteString(buffer.String())
	return nil
}

// fixUsrMerge creates the top-level lib/bin/sbin -> usr/... symlinks that
// Debian's usrmerge migration normally provides. Cross SDK rootfs archives are
// often assembled without them, which breaks qemu-user (`-L <sysroot>`): the
// guest binary's PT_INTERP is /lib/ld-linux*.so.*, and resolving it under
// <sysroot> requires <sysroot>/lib.
func fixUsrMerge(sysRoot string) error {
	for _, name := range []string{"lib", "bin", "sbin"} {
		link := filepath.Join(sysRoot, name)
		if _, err := os.Lstat(link); err == nil {
			continue // already a symlink or directory — leave it alone
		} else if !os.IsNotExist(err) {
			return err
		}

		// Only merge when the usr/ counterpart actually exists.
		if !fileio.PathExists(filepath.Join(sysRoot, "usr", name)) {
			continue
		}
		if err := os.Symlink(filepath.Join("usr", name), link); err != nil {
			return err
		}
	}
	return nil
}

// syncResolvConf points the sysroot's resolver at the build machine's DNS.
// qemu-user resolves the emulated process's /etc/resolv.conf under the sysroot
// (-L), so a rootfs captured from a board image keeps the board's nameservers,
// which are unreachable here and stall every lookup.
func syncResolvConf(sysRoot string) error {
	bytes, err := os.ReadFile("/etc/resolv.conf")
	if err != nil || !fileio.PathExists(filepath.Join(sysRoot, "etc")) {
		return nil // Windows host, or a rootfs without /etc
	}

	// Never write through a symlink: images may link it to /run/systemd/...,
	// where a write would either fail or hit the host's own file.
	path := filepath.Join(sysRoot, "etc", "resolv.conf")
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	if err := os.WriteFile(path, bytes, 0o644); err != nil {
		return err
	}
	return os.Chmod(path, 0o644)
}
