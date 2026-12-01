package git

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/celer-pkg/celer/internal/dirs"
	"github.com/celer-pkg/celer/internal/logger"
)

const (
	maxDiffLines = 160
	maxDiffWidth = 200
)

// SprintDiff report the changed and context lines of a `git diff -U3` between two texts.
func SprintDiff(left, right []byte) (string, error) {
	lines, err := diffLines(left, right)
	if err != nil {
		return "", err
	}
	return formatDiff(lines, true), nil
}

// SprintDiffPlain is like SprintDiff but without ANSI styling, suitable for
// writing to log files.
func SprintDiffPlain(left, right []byte) (string, error) {
	lines, err := diffLines(left, right)
	if err != nil {
		return "", err
	}
	return formatDiff(lines, false), nil
}

// diffLines returns the changed and context lines of a `git diff -U3` between two texts.
func diffLines(left, right []byte) ([]string, error) {
	tmpDir, err := dirs.NewTmpFilesDir()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	leftPath := filepath.Join(tmpDir, "left")
	rightPath := filepath.Join(tmpDir, "right")
	if err := os.WriteFile(leftPath, left, os.ModePerm); err != nil {
		return nil, fmt.Errorf("failed to write %s -> %w", leftPath, err)
	}
	if err := os.WriteFile(rightPath, right, os.ModePerm); err != nil {
		return nil, fmt.Errorf("failed to write %s -> %w", rightPath, err)
	}

	// --no-index compares two plain files, so this works outside any repository and never touches one.
	// git exits with 1 when the files differ, which is exactly the case here:
	// Output() still returns the diff it wrote.
	output, err := exec.Command("git", "diff", "--no-index", "--no-color",
		"--no-ext-diff", "--unified=3", "--", leftPath, rightPath).Output()
	// Only a real failure is an error, not the "they differ" exit code.
	if exitErr, ok := err.(*exec.ExitError); err != nil && (!ok || exitErr.ExitCode() != 1) {
		return nil, err
	}

	var (
		lines  []string
		inHunk bool
	)
	for line := range strings.SplitSeq(string(output), "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case inHunk:
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// PrintDiff print the changed and context lines of a `git diff -U3` between two texts.
func PrintDiff(left, right []byte) error {
	diff, err := SprintDiff(left, right)
	if err != nil {
		return err
	}

	// Print diff warning message.
	if diff != "" {
		text := fmt.Sprintf("Cached meta differs from this workspace computes:\n%s"+
			"\nNote: '-' is the meta that cached, '+' is what this workspace computes.", diff)
		logger.PrintWarning("%s", text)
	}
	return nil
}

// formatDiff renders a diff the way a build log is read: '+' green, '-' red,
// context muted, and capped so a large diff cannot bury the rest of the log.
// With styled=false the same lines are rendered without ANSI codes.
func formatDiff(lines []string, styled bool) string {
	if len(lines) == 0 {
		return ""
	}

	shown := lines
	if len(shown) > maxDiffLines {
		shown = shown[:maxDiffLines]
	}

	var builder strings.Builder
	for _, line := range shown {
		line = truncateLine(line)
		if styled {
			builder.WriteString(logger.Sprintf(diffLineStyle(line), "%s\n", line))
		} else {
			fmt.Fprintf(&builder, "%s\n", line)
		}
	}
	if len(lines) > len(shown) {
		more := fmt.Sprintf("... %d more lines\n", len(lines)-len(shown))
		if styled {
			builder.WriteString(logger.Sprintf(logger.Hint, "%s", more))
		} else {
			builder.WriteString(more)
		}
	}
	return builder.String()
}

func diffLineStyle(line string) *logger.Style {
	switch {
	case strings.HasPrefix(line, "+"):
		return logger.Pass
	case strings.HasPrefix(line, "-"):
		return logger.New(logger.Red)
	default:
		return logger.Muted
	}
}

// truncateLine cuts a line to a width a build log can show.
func truncateLine(line string) string {
	if runes := []rune(line); len(runes) > maxDiffWidth {
		return string(runes[:maxDiffWidth]) + "..."
	}
	return line
}
