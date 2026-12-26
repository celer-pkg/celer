package configs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/internal/cmd"
	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/fileio"
	"github.com/celer-pkg/celer/internal/logger"
)

// Development / build-only suffixes that are never needed at runtime.
var stripSkipSuffixes = []string{
	".a", ".lib", ".la",
	".h", ".hpp", ".hh", ".hxx", ".h++", ".inl", ".ipp", ".tcc", ".inc",
	".cmake", ".pc", ".pdb",
	".o", ".obj",
	".exp", ".ilk", ".idb",
}

// Path segments that mark whole trees as non-runtime (matched case-insensitively).
var stripSkipFolders = []string{
	"include",
	"cmake",
	"pkgconfig",
	"man",
	"doc",
	"info",
	"aclocal",
	"host",
}

// Strip builds a runtime-oriented tree under workspace/stripped/<libraryFolder>/.
//
// Kept:
//   - ELF / PE binaries and shared libraries (written via strip -o)
//   - Runtime companions: shell scripts, config/data files, and version symlinks
//
// Dropped:
//   - Static libraries, headers, CMake/pkg-config metadata, PDBs, and related build trees
//
// If toolchain.strip is not configured, binaries are copied without stripping.
// On Windows, use a PE-capable tool such as llvm-strip.
func (c *Celer) Strip() error {
	installedDir := c.InstalledDir()
	if !fileio.PathExists(installedDir) {
		return fmt.Errorf("installed directory does not exist: %s", installedDir)
	}

	stripTool, configured := c.resolveStripTool()
	if stripTool == "" {
		toolchain := c.Platform().GetToolchain()
		if configured {
			logger.PrintWarning("Strip tool %q not found under %q; copying binaries without stripping.", strings.TrimSpace(toolchain.GetSTRIP()), toolchain.GetAbsDir())
		} else {
			logger.PrintInfo("Strip tool is not configured for %q; copying binaries without stripping.", c.Platform().GetName())
		}
	}

	strippedDir := filepath.Join(dirs.WorkspaceDir, "stripped", c.LibraryFolder())
	logger.Printf(logger.Title, "\n[strip: %s]\n\n", c.LibraryFolder())

	return filepath.WalkDir(installedDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relPath, err := filepath.Rel(installedDir, path)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}
		relPath = filepath.ToSlash(relPath)

		if d.IsDir() {
			if shouldSkipStripDir(relPath) {
				return filepath.SkipDir
			}
			return nil
		}

		if shouldSkipStripFile(path, relPath) {
			return nil
		}

		destPath := filepath.Join(strippedDir, relPath)
		if err := os.MkdirAll(filepath.Dir(destPath), os.ModePerm); err != nil {
			return err
		}

		// Preserve .so soname symlinks and other links as-is.
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if err := fileio.CopyFile(path, destPath); err != nil {
				return fmt.Errorf("failed to copy symlink %s -> %w", path, err)
			}
			printStripLog("strip -> copy", relPath)
			return nil
		}

		if stripTool != "" && fileio.IsStrippableBinary(path) {
			output, err := cmd.NewExecutor("", stripTool, "-o", destPath, path).ExecuteOutput()
			if err != nil {
				// Keep the file unstripped instead of failing the whole tree.
				logger.PrintWarning("Failed to strip %s, copying it unchanged.\n%s\n%v.", path, output, err)
				if rmErr := os.Remove(destPath); rmErr != nil && !os.IsNotExist(rmErr) {
					return rmErr
				}
			} else {
				printStripLog("strip -> lib|bin", relPath)
				return nil
			}
		}

		// Do copy when no strip tool was found, the file is not a strippable
		// binary (configs, shell scripts, firmware images, etc.), or stripping
		// it failed.
		if err := fileio.CopyFile(path, destPath); err != nil {
			return fmt.Errorf("failed to copy %s -> %w", path, err)
		}
		printStripLog("strip -> copy", relPath)

		return nil
	})
}

// resolveStripTool returns the absolute path of the configured strip tool and
// whether one was configured at all.
func (c *Celer) resolveStripTool() (string, bool) {
	toolchain := c.Platform().GetToolchain()
	stripBin := strings.TrimSpace(toolchain.GetSTRIP())
	if stripBin == "" {
		return "", false
	}

	candidates := []string{stripBin}
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(stripBin), ".exe") {
		candidates = append(candidates, stripBin+".exe")
	}

	absDir := toolchain.GetAbsDir()
	for _, name := range candidates {
		if filepath.IsAbs(name) {
			if isStripToolFile(name) {
				return name, true
			}
			continue
		}
		if absDir != "" {
			joined := filepath.Join(absDir, name)
			if isStripToolFile(joined) {
				return joined, true
			}
		}
	}

	return "", true
}

func isStripToolFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func printStripLog(op, relPath string) {
	// Align action tags: [copy ] / [strip]
	logger.Printf(logger.Hint, "[✔] [%-5s] %s\n", op, relPath)
}

func shouldSkipStripDir(relPath string) bool {
	for part := range strings.SplitSeq(filepath.ToSlash(relPath), "/") {
		if slices.Contains(stripSkipFolders, strings.ToLower(part)) {
			return true
		}
	}
	return false
}

func shouldSkipStripFile(path, relPath string) bool {
	if shouldSkipStripDir(filepath.Dir(relPath)) {
		return true
	}

	lower := strings.ToLower(path)
	for _, suffix := range stripSkipSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}
