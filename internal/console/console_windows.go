//go:build windows

// Package console prepares the terminal window.
package console

import "golang.org/x/sys/windows"

// Setup makes the Windows console print UTF-8 (accents, ✓, the block font) and ANSI colors.
func Setup() {
	windows.SetConsoleOutputCP(65001)
	windows.SetConsoleCP(65001)
	if h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); err == nil {
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
		}
	}
}
