//go:build !windows

package desktop

// AttachConsole is only needed on Windows; see platform_windows.go.
func AttachConsole() {}
