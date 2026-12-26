//go:build windows

package logger

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableVirtualTerminal makes the Windows console process ANSI escapes and
// control characters. Some consoles and child programs leave VT processing or
// processed output disabled, which renders ESC/LF as glyphs instead of colors
// and line breaks.
func enableVirtualTerminal() bool {
	handle := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return false
	}

	want := mode | windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if want != mode {
		if err := windows.SetConsoleMode(handle, want); err != nil {
			return false
		}
	}
	return true
}
