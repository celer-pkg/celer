package logger

import (
	"os"
	"strings"
	"sync"

	"golang.org/x/term"
)

var (
	// outputMutex serializes stdout to prevent output from concurrent tasks from mixing together.
	outputMutex sync.Mutex

	// inProgressLine reports whether the terminal's current line is an
	// in-progress print (one that did not end with '\n'). Before starting a new
	// line we clear it so a following '\n' can't orphan it.
	inProgressLine bool
)

// isTerminal reports whether stdout is an interactive terminal. On Windows it
// also enables VT processing and processed output so ANSI colors and line
// breaks render correctly.
func isTerminal() bool {
	return term.IsTerminal(int(os.Stdout.Fd())) && enableVirtualTerminal()
}

// writeStdout writes one logical chunk to stdout under outputMutex.
func writeStdout(style *Style, content string, inline bool) {
	outputMutex.Lock()
	defer outputMutex.Unlock()

	tty := isTerminal()
	if !inline && inProgressLine && tty {
		os.Stdout.WriteString("\r\033[K")
	}
	if inline && tty {
		os.Stdout.WriteString("\r")
	}
	os.Stdout.WriteString(style.Apply(content))
	inProgressLine = tty && !strings.HasSuffix(content, "\n")
}
