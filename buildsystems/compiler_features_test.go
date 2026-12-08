package buildsystems

import (
	"runtime"
	"strings"
	"testing"

	"github.com/celer-pkg/celer/context"
)

type fakeProbeToolchain struct {
	context.Toolchain
	name string
}

func (f fakeProbeToolchain) GetName() string { return f.name }

// TestHostBuildUsesNativeCompiler pins the truth table of the probe's
// compiler choice. The conditions are AND-ed: HostDev is necessary but not
// sufficient — Windows and msvc/clang-cl builds keep the toolchain compiler,
// and target builds always use the toolchain compiler.
func TestHostBuildUsesNativeCompiler(t *testing.T) {
	tests := []struct {
		name      string
		hostDev   bool
		toolchain string
		want      bool
	}{
		{"target build with gcc keeps toolchain", false, "gcc", false},
		{"target build with clang keeps toolchain", false, "clang", false},
		{"host build with gcc uses native", true, "gcc", runtime.GOOS != "windows"},
		{"host build with clang uses native", true, "clang", runtime.GOOS != "windows"},
		{"host build with qcc uses native", true, "qcc", runtime.GOOS != "windows"},
		{"host build with msvc keeps toolchain", true, "msvc", false},
		{"host build with clang-cl keeps toolchain", true, "clang-cl", false},
	}

	for _, test := range tests {
		config := &BuildConfig{HostDev: test.hostDev}
		got := config.hostBuildUsesNativeCompiler(fakeProbeToolchain{name: test.toolchain})
		if got != test.want {
			t.Errorf("%s: hostBuildUsesNativeCompiler() = %t, want %t", test.name, got, test.want)
		}
	}
}

func TestCompilerFeatureSource(t *testing.T) {
	source := compilerFeatureSource([]string{
		"span",
		"<ranges>",
		"__cpp_lib_constexpr_string>=201907",
		"__cpp_lib_bit_cast",
		"",
		"not a valid feature",
	})

	for _, want := range []string{
		"#include <version>",
		"#include <span>",
		"#include <ranges>",
		"#if !defined(__cpp_lib_constexpr_string) || (__cpp_lib_constexpr_string < 201907)",
		"#ifndef __cpp_lib_bit_cast",
		"int main()",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("source does not contain %q:\n%s", want, source)
		}
	}

	for _, unexpected := range []string{
		"not a valid feature",
		"#include <not",
	} {
		if strings.Contains(source, unexpected) {
			t.Errorf("source should not contain %q:\n%s", unexpected, source)
		}
	}
}

func TestParseCompilerFeature(t *testing.T) {
	valid := []struct {
		raw     string
		macro   bool
		name    string
		version string
	}{
		{"span", false, "span", ""},
		{"<ranges>", false, "ranges", ""},
		{" bits/stdc++.h ", false, "bits/stdc++.h", ""},
		{"__cpp_lib_span", true, "__cpp_lib_span", ""},
		{"__cpp_lib_span>=202011", true, "__cpp_lib_span", "202011"},
		{"__cplusplus >= 202002L", true, "__cplusplus", "202002L"},
		{"_MSC_VER>=1920", true, "_MSC_VER", "1920"},
	}

	for _, test := range valid {
		feature, err := parseCompilerFeature(test.raw)
		if err != nil {
			t.Errorf("parseCompilerFeature(%q) returned error: %v", test.raw, err)
			continue
		}
		if feature.macro != test.macro || feature.name != test.name || feature.version != test.version {
			t.Errorf("parseCompilerFeature(%q) = %+v, want macro=%t name=%q version=%q",
				test.raw, feature, test.macro, test.name, test.version)
		}
	}

	invalid := []string{
		"",
		"   ",
		"span>=2020",
		"span ranges",
		"__cpp_lib_span>=",
		"__cpp_lib_span>=abc",
		"__has_include(<version>)",
		"<>",
		"<span",
		"span>",
		"span;rm -rf /",
		"span\n#include <evil>",
	}

	for _, raw := range invalid {
		if _, err := parseCompilerFeature(raw); err == nil {
			t.Errorf("parseCompilerFeature(%q) should return an error", raw)
		}
	}
}

func TestCompilesSources(t *testing.T) {
	tests := []struct {
		buildSystem string
		want        bool
	}{
		{"cmake", true},
		{"cmake@3.28.0", true},
		{"makefiles", true},
		{"prebuilt", false},
		{"nobuild", false},
	}

	for _, test := range tests {
		config := BuildConfig{BuildSystem: test.buildSystem}
		if got := config.compilesSources(); got != test.want {
			t.Errorf("compilesSources(%q) = %t, want %t", test.buildSystem, got, test.want)
		}
	}
}

func TestBuildConfigValidateCompilerFeatures(t *testing.T) {
	valid := BuildConfig{
		BuildSystem:      "cmake",
		CompilerFeatures: []string{"span", "<ranges>", "__cpp_lib_span>=202011"},
	}
	if err := valid.Validate(); err != nil {
		t.Errorf("Validate() rejected valid compiler_features: %v", err)
	}

	invalid := BuildConfig{
		BuildSystem:      "cmake",
		CompilerFeatures: []string{"span>=2020"},
	}
	if err := invalid.Validate(); err == nil {
		t.Error("Validate() accepted an invalid compiler_features entry")
	}
}
