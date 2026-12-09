package expr

import "testing"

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
