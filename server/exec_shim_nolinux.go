//go:build !linux

package server

// Landlock exists only on Linux; elsewhere the executor has no write
// confinement to apply.
func confineWrites() {}
