package expr

import "testing"

func TestFormatSize(t *testing.T) {
	tests := []struct {
		name string
		size int64
		want string
	}{
		{"0 bytes", 0, "0.00 B"},
		{"1023 bytes", 1023, "1023.00 B"},
		{"1024 bytes", KB, "1.00 KB"},
		{"1536 bytes", KB + 512, "1.50 KB"},
		{"1 MB", MB, "1.00 MB"},
		{"1.25 MB", MB + MB/4, "1.25 MB"},
		{"1 GB", GB, "1.00 GB"},
		{"1.5 GB", GB + GB/2, "1.50 GB"},
		{"10 GB", 10 * GB, "10.00 GB"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := FormatSize(test.size); got != test.want {
				t.Fatalf("FormatSize(%d) = %q, want %q", test.size, got, test.want)
			}
		})
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		name    string
		seconds int64
		want    string
	}{
		{"zero", 0, "0s"},
		{"seconds", 45, "45s"},
		{"minute boundary", 60, "1m 0s"},
		{"minutes and seconds", 150, "2m 30s"},
		{"max minutes", 3599, "59m 59s"},
		{"hour boundary", 3600, "1h 0m 0s"},
		{"hours minutes seconds", 3661, "1h 1m 1s"},
		{"over a day", 90061, "25h 1m 1s"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := FormatDuration(test.seconds); got != test.want {
				t.Fatalf("FormatDuration(%d) = %q, want %q", test.seconds, got, test.want)
			}
		})
	}
}

func TestIf(t *testing.T) {
	if got := If(true, "yes", "no"); got != "yes" {
		t.Fatalf("If(true, %q, %q) = %q, want %q", "yes", "no", got, "yes")
	}
	if got := If(false, "yes", "no"); got != "no" {
		t.Fatalf("If(false, %q, %q) = %q, want %q", "yes", "no", got, "no")
	}
	if got := If(true, 1, 2); got != 1 {
		t.Fatalf("If(true, 1, 2) = %d, want 1", got)
	}
	if got := If(false, 1, 2); got != 2 {
		t.Fatalf("If(false, 1, 2) = %d, want 2", got)
	}
}

func TestUpperFirst(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", "Hello"},
		{"HELLO", "Hello"},
		{"hELLO", "Hello"},
		{"a", "A"},
		{"A", "A"},
		{"goLang", "Golang"},
	}

	for _, test := range tests {
		if got := UpperFirst(test.input); got != test.want {
			t.Errorf("UpperFirst(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestGetMinorVersion(t *testing.T) {
	tests := map[string]string{
		"":            "",
		"5":           "5",
		"5.11":        "5.11",
		"5.11.13":     "5.11",
		"5.11.13.4":   "5.11",
		"v1.2.3-rc.1": "v1.2",
	}

	for raw, want := range tests {
		if got := GetMinorVersion(raw); got != want {
			t.Errorf("GetMinorVersion(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestCompareVersion(t *testing.T) {
	tests := []struct {
		first  string
		second string
		want   int // sign of the result
	}{
		{"9.5", "9.5", 0},
		{"9.5.0", "9.5.2", -1}, // full compare: patch matters here (callers truncate first)
		{"9.5", "9.4.9", 1},
		{"9.5", "11.5.0", -1},
		{"9.5", "10.0.1", -1},
		// Numeric, not string order: "10" > "9", "10" minor > "5" minor.
		{"9.10", "9.5", 1},
		{"10.0", "9.99", 1},
		// Fewer segments mean the rest count as 0.
		{"9", "9.5", -1},
		{"9.5", "9", 1},
		// Padding equality: extra zero segments are equal to their absence.
		{"9.5.0", "9.5", 0},
		{"9", "9.0.0", 0},
		{"14.50", "14.44", 1},
		{"14.44", "14.50.35717", -1},
	}

	for _, test := range tests {
		got := CompareVersion(test.first, test.second)
		if (got < 0) != (test.want < 0) || (got > 0) != (test.want > 0) {
			t.Errorf("CompareVersion(%q, %q) = %d, want sign %d", test.first, test.second, got, test.want)
		}
	}
}

func TestFormatProcessor(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"amd64", "x86_64"},
		{"x86_64", "x86_64"},
		{"AMD64", "x86_64"},
		{" x86_64 ", "x86_64"},
		{"arm64", "aarch64"},
		{"aarch64", "aarch64"},
		{"AARCH64", "aarch64"},
		{"386", "i386"},
		{"i386", "i386"},
		{"i486", "i386"},
		{"i586", "i386"},
		{"i686", "i386"},
		{"arm", "arm"},
		{"armv7", "arm"},
		{"armv7l", "arm"},
		{"armhf", "arm"},
		{"ARMHF", "arm"},
		{"riscv64", "riscv64"},
		{" RISC-V ", "risc-v"},
		{"", ""},
	}

	for _, test := range tests {
		if got := FormatProcessor(test.input); got != test.want {
			t.Errorf("FormatProcessor(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}
