package buildsystems

import (
	"strings"
	"testing"
)

func TestCompilerFeatureSource(t *testing.T) {
	source := compilerFeatureSource([]string{
		"span",
		"<ranges>",
		"__cpp_lib_constexpr_string>=201907",
		"__cpp_lib_bit_cast",
	})

	for _, want := range []string{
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
}
