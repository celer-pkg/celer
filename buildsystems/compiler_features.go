package buildsystems

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/celer-pkg/celer/configs/toolchains"
	"github.com/celer-pkg/celer/context"
	"github.com/celer-pkg/celer/internal/dirs"
)

// CheckCompilerFeatures verifies that the toolchain compiler can build a
// translation unit using every entry in CompilerFeatures.
func (b *BuildConfig) CheckCompilerFeatures() error {
	if len(b.CompilerFeatures) == 0 {
		return nil
	}

	// build_system with "prebuilt" and "nobuild" should not be tested.
	if !b.compilesSources() {
		return nil
	}

	toolchain := b.Ctx.Platform().GetToolchain()
	standard := b.CXXStandard
	if standard == "" {
		standard = toolchain.GetCXXStandard()
	}

	if err := os.MkdirAll(dirs.TmpDir, os.ModePerm); err != nil {
		return fmt.Errorf("failed to create tmp dir for compiler feature probe -> %w", err)
	}
	dir, err := os.MkdirTemp(dirs.TmpDir, "compiler-features-")
	if err != nil {
		return fmt.Errorf("failed to create compiler feature probe dir -> %w", err)
	}
	defer os.RemoveAll(dir)

	probePath := filepath.Join(dir, "probe.cpp")
	compilerSource := compilerFeatureSource(b.CompilerFeatures)
	if err := os.WriteFile(probePath, []byte(compilerSource), 0o644); err != nil {
		return fmt.Errorf("failed to write compiler feature probe -> %w", err)
	}
	baselinePath := filepath.Join(dir, "baseline.cpp")
	if err := os.WriteFile(baselinePath, []byte(probePrelude+probeMain), 0o644); err != nil {
		return fmt.Errorf("failed to write baseline probe -> %w", err)
	}

	compiler, prefix, err := b.compilerCommand(toolchain)
	if err != nil {
		return err
	}
	args := b.compilerProbeArgs(toolchain, standard)
	env, err := b.compilerProbeEnv(toolchain)
	if err != nil {
		return err
	}

	// The probe environment is passed to the command only.
	run := func(source string) ([]byte, error) {
		cmd := exec.Command(compiler, slices.Concat(prefix, args, []string{source})...)
		cmd.Env = env
		return cmd.CombinedOutput()
	}

	output, err := run(probePath)
	if err != nil {
		// Recompile without any feature checks: if the baseline fails too, the
		// toolchain or probe environment is broken rather than a feature missing.
		if baselineOutput, baselineErr := run(baselinePath); baselineErr != nil {
			return fmt.Errorf("toolchain %s %s cannot compile a basic C++ probe (check the toolchain, cxx_standard and rootfs): %s",
				toolchain.GetName(), toolchain.GetVersion(), strings.TrimSpace(string(baselineOutput)))
		}

		return fmt.Errorf("toolchain %s %s does not support compiler feature(s) [%s]: %s",
			toolchain.GetName(), toolchain.GetVersion(),
			strings.Join(b.CompilerFeatures, ", "), strings.TrimSpace(string(output)))
	}

	return nil
}

// compilesSources reports whether the build system actually invokes a compiler.
func (b *BuildConfig) compilesSources() bool {
	name, _, _, err := b.parseBuildSystem(b.BuildSystem)
	if err != nil {
		return true
	}
	return name != "prebuilt" && name != "nobuild"
}

// compilerCommand resolves the C++ compiler the build would use and splits it
// into the executable and leading args (for example a ccache wrapper).
func (b *BuildConfig) compilerCommand(toolchain context.Toolchain) (string, []string, error) {
	var cxx string
	if b.hostBuildUsesNativeCompiler(toolchain) {
		cxx = hostCompiler()
		if cxx == "" {
			return "", nil, fmt.Errorf("no native C++ compiler found for host build (tried c++, g++, clang++)")
		}
	} else {
		cxx = toolchain.GetCXX()

		// The real build lets a port override CXX via envs (see
		// Toolchain.buildEnvVars); the probe must use the same compiler.
		for _, item := range b.Envs {
			key, value, ok := strings.Cut(item, "=")
			if !ok || strings.TrimSpace(key) != "CXX" {
				continue
			}
			if value = strings.TrimSpace(value); value != "" {
				cxx = value
			}
		}
	}

	fields := strings.Fields(cxx)
	if len(fields) == 0 {
		return "", nil, fmt.Errorf("toolchain %s has no C++ compiler", toolchain.GetName())
	}
	compiler, err := exec.LookPath(fields[0])
	if err != nil {
		return "", nil, fmt.Errorf("toolchain %s %s compiler %q is not found",
			toolchain.GetName(), toolchain.GetVersion(), fields[0])
	}
	return compiler, fields[1:], nil
}

// hostBuildUsesNativeCompiler reports whether this port's sources are compiled by
// the machine's native compiler rather than the (possibly cross) toolchain compiler.
func (b *BuildConfig) hostBuildUsesNativeCompiler(toolchain context.Toolchain) bool {
	// Target builds always compile with the toolchain compiler.
	if !b.HostDev && !b.DevDep {
		return false
	}

	// Windows: cl is not on PATH (it lives in the Visual Studio environment),
	// and the toolchain compiler is the right one anyway.
	if runtime.GOOS == "windows" {
		return false
	}

	// msvc/clang-cl keep the toolchain envs even for host builds (cl needs
	// them); the other toolchains are cross or already the native compiler.
	name := toolchain.GetName()
	return name != "msvc" && name != "clang-cl"
}

// compilerProbeArgs builds the compiler flags that mirror a real compile as
// closely as possible for a syntax-only check.
func (b *BuildConfig) compilerProbeArgs(toolchain context.Toolchain, standard string) []string {
	var args []string

	hostBuild := b.hostBuildUsesNativeCompiler(toolchain)
	msvcStyle := toolchain.GetName() == "msvc" || toolchain.GetName() == "clang-cl"
	if msvcStyle {
		// /nologo: suppresses the startup banner.
		// /Zs: cl's "syntax check only" - full front-end check with no object output.
		args = append(args, "/nologo", "/Zs")
		if standard != "" {
			args = append(args, "/std:"+standard)
		}
	} else {
		// -fsyntax-only: runs the front end only and skips code generation, so the probe leaves no artifacts behind.
		args = append(args, "-fsyntax-only")
		if standard != "" {
			args = append(args, "-std="+standard)
		}

		if !hostBuild {
			// Multi-target Clang drivers need the triple CMake passes through CMAKE_CXX_COMPILER_TARGET.
			if target := strings.TrimSpace(toolchain.GetCXXCompilerTarget()); target != "" && toolchain.GetName() == "clang" {
				args = append(args, "--target="+target)
			}
			if rootfs := b.Ctx.Platform().GetRootFS(); rootfs != nil {
				args = append(args, "--sysroot="+rootfs.GetAbsDir())
			}
			args = append(args, toolchain.RuntimeFlags()...)

			// Driver-specific flags (for example QCC's -V target variant) and
			// the toolchain's configured cxxflags are part of every real compile.
			args = append(args, toolchain.GetBuiltinCXXFlags()...)
			args = append(args, toolchain.GetCXXFlags()...)
		}
	}
	return args
}

func (b *BuildConfig) compilerProbeEnv(toolchain context.Toolchain) ([]string, error) {
	env := os.Environ()

	switch toolchain.GetName() {
	case "qcc":
		// qcc needs QNX_HOST/QNX_TARGET to function (see qcc.go); ReadQNXEnvs
		// is the same source the real build uses.
		qnxEnvs, err := toolchains.ReadQNXEnvs(toolchain)
		if err != nil {
			return nil, fmt.Errorf("failed to read QNX environment for compiler feature probe -> %w", err)
		}
		for _, key := range []string{"QNX_HOST", "QNX_TARGET"} {
			if value := qnxEnvs[key]; value != "" {
				env = appendEnvVar(env, key, value)
			}
		}

	case "msvc", "clang-cl":
		// cl.exe finds its headers through INCLUDE; a real build gets this
		// from vcvarsall (preConfigure), which runs after this preflight.
		if msvc := toolchain.GetMSVC(); msvc != nil && len(msvc.Includes) > 0 {
			env = appendEnvVar(env, "INCLUDE", strings.Join(msvc.Includes, string(os.PathListSeparator)))
		}
	}

	return env, nil
}

// appendEnvVar sets key to value in an os.Environ()-style list, replacing any
// existing entry.
func appendEnvVar(env []string, key, value string) []string {
	entry := key + "=" + value
	for index, item := range env {
		if strings.HasPrefix(item, key+"=") {
			env[index] = entry
			return env
		}
	}
	return append(env, entry)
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

type compilerFeature struct {
	macro   bool
	name    string
	version string
}

var (
	// compilerFeatureMacroNameRe matches a C/C++ identifier:
	// Pattern: a letter or underscore first, then letters, digits or underscores.
	// Example: "__cpp_lib_span", "_MSC_VER".
	//
	// The name is embedded in an "#if defined(<name>)" line, so only identifiers
	// are accepted and preprocessor injection stays out of the probe source.
	compilerFeatureMacroNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	// compilerFeatureMacroValueRe matches an integer literal:
	// Pattern: decimal or hexadecimal digits, with an optional C/C++ suffix
	//          (L, u, LL, ...).
	// Example: "201907", "0x1000", "202002L".
	//
	// The value is embedded in an "#if (<macro> < <value>)" line and must be
	// comparable by the preprocessor.
	compilerFeatureMacroValueRe = regexp.MustCompile(`^(0[xX][0-9a-fA-F]+|[0-9]+)[uUlL]*$`)

	// compilerFeatureHeaderRe matches a header path:
	// Pattern: an alphanumeric or underscore first character, then word
	//          characters, '.', '/', '+' or '-'.
	// Example: "span", "bits/stdc++.h", "experimental/optional".
	//
	// The path is embedded in an "#include" directive, so whitespace, quotes,
	// angle brackets and backslashes are rejected.
	compilerFeatureHeaderRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./+\-]*$`)
)

// parseCompilerFeature validates and splits one compiler_features entry.
// Entries starting with '_' are feature-test macros (optionally with a
// ">=<value>" minimum); everything else is a standard header, with or without
// surrounding angle brackets.
func parseCompilerFeature(raw string) (compilerFeature, error) {
	feature := strings.TrimSpace(raw)
	if feature == "" {
		return compilerFeature{}, fmt.Errorf("compiler_features contains an empty entry")
	}

	if strings.HasPrefix(feature, "_") {
		name, version, hasMin := strings.Cut(feature, ">=")
		name, version = strings.TrimSpace(name), strings.TrimSpace(version)
		if !compilerFeatureMacroNameRe.MatchString(name) {
			return compilerFeature{}, fmt.Errorf("invalid compiler feature-test macro %q", raw)
		}
		if hasMin {
			if !compilerFeatureMacroValueRe.MatchString(version) {
				return compilerFeature{}, fmt.Errorf("invalid minimum version %q in compiler feature %q", version, raw)
			}
		} else if strings.ContainsAny(feature, "<>") {
			return compilerFeature{}, fmt.Errorf("invalid compiler feature-test macro %q", raw)
		}
		return compilerFeature{macro: true, name: name, version: version}, nil
	}

	header := feature
	if strings.ContainsAny(header, "<>") {
		if !strings.HasPrefix(header, "<") || !strings.HasSuffix(header, ">") || len(header) < 3 {
			return compilerFeature{}, fmt.Errorf("invalid compiler feature header %q", raw)
		}
		header = header[1 : len(header)-1]
	}
	if !compilerFeatureHeaderRe.MatchString(header) {
		return compilerFeature{}, fmt.Errorf("invalid compiler feature header %q", raw)
	}
	return compilerFeature{name: header}, nil
}

func compilerFeatureSource(features []string) string {
	var builder strings.Builder
	builder.WriteString(probePrelude)

	for _, raw := range features {
		feature, err := parseCompilerFeature(raw)
		if err != nil {
			// Invalid entries are rejected by BuildConfig.Validate() before a
			// build starts; skip them here so a malformed list cannot inject
			// arbitrary preprocessor lines into the probe.
			continue
		}

		if feature.macro {
			if feature.version != "" {
				fmt.Fprintf(&builder, probeMacroMin, feature.name, feature.version)
			} else {
				fmt.Fprintf(&builder, probeMacro, feature.name)
			}
			continue
		}
		fmt.Fprintf(&builder, probeHeader, feature.name)
	}

	builder.WriteString(probeMain)
	return builder.String()
}

func hostCompiler() string {
	for _, candidate := range []string{"c++", "g++", "clang++"} {
		if compiler, err := exec.LookPath(candidate); err == nil {
			return compiler
		}
	}
	return ""
}
