package expr

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

func FormatSize(byteSize int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)

	var size float64
	var unit string

	switch {
	case byteSize < KB:
		size = float64(byteSize)
		unit = "B"
	case byteSize < MB:
		size = float64(byteSize) / KB
		unit = "KB"
	case byteSize < GB:
		size = float64(byteSize) / MB
		unit = "MB"
	default:
		size = float64(byteSize) / GB
		unit = "GB"
	}

	return fmt.Sprintf("%.2f %s", size, unit)
}

// FormatDuration converts seconds to a human-readable form (e.g. "45s", "2m 30s").
func FormatDuration(seconds int64) string {
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}

	minutes := seconds / 60
	secs := seconds % 60
	if minutes < 60 {
		return fmt.Sprintf("%dm %ds", minutes, secs)
	}

	hours := minutes / 60
	mins := minutes % 60
	return fmt.Sprintf("%dh %dm %ds", hours, mins, secs)
}

func If[T any](condition bool, first T, second T) T {
	if condition {
		return first
	}
	return second
}

func UpperFirst(text string) string {
	return strings.ToUpper(text[:1]) + strings.ToLower(text[1:])
}

// GetMinorVersion convert a version string to its major.minor part
// (e.g. "5.11.13" -> "5.11", "1.11" -> "1.11").
func GetMinorVersion(version string) string {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 2 {
		return version // Fallback
	}
	return parts[0] + "." + parts[1]
}

// CompareVersion compares two dotted version strings numerically, segment by
// segment (so "9.10" > "9.5" and "10.0" > "9.5", unlike string comparison).
// Missing and non-numeric segments count as 0, so "9.5" == "9.5.0". Returns a
// negative number when first is older than second, 0 when equal, and a
// positive number when newer.
func CompareVersion(first, second string) int {
	a, b := strings.Split(first, "."), strings.Split(second, ".")
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := 0, 0
		if i < len(a) {
			x, _ = strconv.Atoi(a[i])
		}
		if i < len(b) {
			y, _ = strconv.Atoi(b[i])
		}
		if x != y {
			return cmp.Compare(x, y)
		}
	}
	return 0
}

// FormatProcessor unify processor name.
func FormatProcessor(processor string) string {
	switch strings.ToLower(strings.TrimSpace(processor)) {
	case "amd64", "x86_64":
		return "x86_64"
	case "arm64", "aarch64":
		return "aarch64"
	case "386", "i386", "i486", "i586", "i686":
		return "i386"
	case "arm", "armv7", "armv7l", "armhf":
		return "arm"
	default:
		return strings.ToLower(strings.TrimSpace(processor))
	}
}
