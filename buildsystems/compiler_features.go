package buildsystems

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CheckCompilerFeatures verifies that the toolchain compiler can build a
// translation unit using every entry in CompilerFeatures.
func (b *BuildConfig) CheckCompilerFeatures() error {
	if len(b.CompilerFeatures) == 0 {
		return nil
	}

	toolchain := b.Ctx.Platform().GetToolchain()
	standard := b.CXXStandard
	if standard == "" {
		standard = toolchain.GetCXXStandard()
	}

	dir, err := os.MkdirTemp("", "compiler-features-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	sourcePath := filepath.Join(dir, "probe.cpp")
	sourceFile := compilerFeatureSource(b.CompilerFeatures)
	if err := os.WriteFile(sourcePath, []byte(sourceFile), 0o644); err != nil {
		return err
	}

	// Toolchain bin dirs are added to PATH during platform setup.
	fields := strings.Fields(toolchain.GetCXX())
	if len(fields) == 0 {
		return fmt.Errorf("toolchain %s has no C++ compiler", toolchain.GetName())
	}
	compiler, err := exec.LookPath(fields[0])
	if err != nil {
		return fmt.Errorf("toolchain %s %s compiler %q is not found",
			toolchain.GetName(), toolchain.GetVersion(), fields[0])
	}

	var args []string
	if toolchain.GetName() == "msvc" || toolchain.GetName() == "clang-cl" {
		args = []string{"/nologo", "/Zs"}
		if standard != "" {
			args = append(args, "/std:"+standard)
		}
	} else {
		args = []string{"-fsyntax-only"}
		if standard != "" {
			args = append(args, "-std="+standard)
		}
		if rootfs := b.Ctx.Platform().GetRootFS(); rootfs != nil && !b.HostDev {
			args = append(args, "--sysroot="+rootfs.GetAbsDir())
		}
		args = append(args, toolchain.RuntimeFlags()...)
	}
	args = append(args, sourcePath)

	output, err := exec.Command(compiler, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("toolchain %s %s does not support compiler features [%s]: %s",
			toolchain.GetName(), toolchain.GetVersion(),
			strings.Join(b.CompilerFeatures, ", "), strings.TrimSpace(string(output)))
	}
	return nil
}

const (
	probePrelude = `#if defined(__has_include)
#if __has_include(<version>)
#include <version>
#endif
#endif
`
	probeMain  = "int main() { return 0; }\n"
	probeMacro = `#ifndef %[1]s
#error "requires %[1]s"
#endif
`
	probeMacroMin = `#if !defined(%[1]s) || (%[1]s < %[2]s)
#error "requires %[1]s >= %[2]s"
#endif
`
	probeHeader = "#include <%s>\n"
)

func compilerFeatureSource(features []string) string {
	var builder strings.Builder
	builder.WriteString(probePrelude)

	for _, feature := range features {
		feature = strings.TrimSpace(feature)

		switch {
		case feature == "":
			continue

		case strings.HasPrefix(feature, "_"):
			name, version, hasMin := strings.Cut(feature, ">=")
			name, version = strings.TrimSpace(name), strings.TrimSpace(version)
			if hasMin {
				fmt.Fprintf(&builder, probeMacroMin, name, version)
			} else {
				fmt.Fprintf(&builder, probeMacro, name)
			}

		default:
			fmt.Fprintf(&builder, probeHeader, strings.Trim(feature, "<>"))
		}
	}

	builder.WriteString(probeMain)
	return builder.String()
}
