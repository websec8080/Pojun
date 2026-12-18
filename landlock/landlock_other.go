//go:build !linux

package landlock

// Supported reports whether the running kernel offers Landlock. It exists only
// on Linux.
func Supported() bool { return false }

// RestrictWriteTo is a no-op off Linux.
func RestrictWriteTo(dirs []string) error { return nil }
