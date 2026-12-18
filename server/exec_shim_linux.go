//go:build linux

package server

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/chu0119/pojun/landlock"
)

// confineWrites applies a write-only Landlock policy to the executor process:
// after the drop, it may still read and execute anything, but may only create,
// modify and remove files under its own working directory, its home, /tmp and
// /dev. Reading elsewhere stays allowed, so an agent command can still inspect
// its target but cannot plant or delete files anywhere else on the host.
//
// The policy is keyed on the process working directory: it is applied only when
// the command runs inside a task or session tree. The isolation self-test probe
// runs with cwd "/", so it is deliberately not confined. Landlock is
// best-effort: on an old kernel or a failed rule the command still runs, just
// without write confinement.
func confineWrites() {
	home := os.Getenv(envExecHome)
	if home == "" {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	dataDir := filepath.Dir(home)
	// os.Getwd resolves symlinks; the configured data dir may be reached through
	// one, so canonicalise both sides before the containment check.
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	if real, err := filepath.EvalSymlinks(dataDir); err == nil {
		dataDir = real
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	for _, sub := range []string{"tasks", "sessions"} {
		if !pathWithin(filepath.Join(dataDir, sub), cwd) {
			continue
		}
		if err := landlock.RestrictWriteTo([]string{cwd, home, "/tmp", "/dev"}); err != nil {
			fmt.Fprintf(os.Stderr, "pojun: landlock write confinement not applied: %v\n", err)
		}
		return
	}
}
