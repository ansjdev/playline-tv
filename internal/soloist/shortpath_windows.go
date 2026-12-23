//go:build windows

package soloist

import "golang.org/x/sys/windows"

// shortPath returns the 8.3 form of an existing path (C:\Users\NAME~1\...), or the path itself.
func shortPath(p string) string {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, 1024)
	n, err := windows.GetShortPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return p
	}
	return windows.UTF16ToString(buf[:n])
}
