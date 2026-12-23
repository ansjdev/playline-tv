//go:build !windows

// Package console prepares the terminal window.
package console

// Setup does nothing outside Windows: terminals already speak UTF-8.
func Setup() {}
