//go:build linux

package landlock

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/sys/unix"
)

// TestRestrictWriteToBlocksOutside verifies the policy end to end in a helper
// process: no_new_privs must be set first, then the confinement must allow a
// write inside the allowed dir and deny one outside it.
func TestRestrictWriteToBlocksOutside(t *testing.T) {
	if !Supported() {
		t.Skip("landlock unavailable on this kernel")
	}
	root := t.TempDir()
	allowed := filepath.Join(root, "allowed")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{allowed, outside} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command(os.Args[0], "-test.run=TestLandlockWriteHelper")
	cmd.Env = append(os.Environ(),
		"LANDLOCK_HELPER=1",
		"LANDLOCK_ALLOWED="+allowed,
		"LANDLOCK_OUTSIDE="+outside,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helper exited %v: %s", err, out)
	}
}

func TestLandlockWriteHelper(t *testing.T) {
	if os.Getenv("LANDLOCK_HELPER") != "1" {
		t.Skip("helper")
	}
	allowed := os.Getenv("LANDLOCK_ALLOWED")
	outside := os.Getenv("LANDLOCK_OUTSIDE")

	// Landlock requires PR_SET_NO_NEW_PRIVS on the very thread that restricts
	// itself; LockOSThread keeps every subsequent syscall on that thread.
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		t.Fatalf("prctl(PR_SET_NO_NEW_PRIVS): %v", err)
	}
	if err := RestrictWriteTo([]string{allowed}); err != nil {
		t.Fatalf("RestrictWriteTo: %v", err)
	}

	if err := os.WriteFile(filepath.Join(outside, "x"), []byte("x"), 0o644); err == nil {
		t.Fatalf("write outside the allowed dir unexpectedly succeeded")
	}
	if err := os.WriteFile(filepath.Join(allowed, "y"), []byte("y"), 0o644); err != nil {
		t.Fatalf("write inside the allowed dir failed: %v", err)
	}
}
