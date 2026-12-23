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

// isTerminal reports whether stdout is an interactive terminal. Inline progress
// output (carriage-return overwrites) only makes sense there: in a non-terminal
// log such as Jenkins's, '\r' hides line breaks from line-based log viewers until
// the page is reloaded, so ANSI styles don't render live.
func isTerminal() bool {
	return term.IsTerminal(int(os.Stdout.Fd()))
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
