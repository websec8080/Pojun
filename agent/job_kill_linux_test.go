//go:build linux

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestPathUnderDir(t *testing.T) {
	cases := []struct {
		path, dir string
		want      bool
	}{
		{"/a/b/c", "/a/b", true},
		{"/a/b", "/a/b", true},
		{"/a/b/c/d", "/a/b", true},
		{"/a/bc", "/a/b", false},
		{"/a", "/a/b", false},
		{"/a/b/../c", "/a/b", false},
	}
	for _, c := range cases {
		if got := pathUnderDir(c.path, c.dir); got != c.want {
			t.Errorf("pathUnderDir(%q, %q) = %v, want %v", c.path, c.dir, got, c.want)
		}
	}
}

// TestKillTaskOrphans verifies the sweep reaps a detached (setsid) process that
// keeps the task dir as its cwd — the survivor a double-fork/setsid escape
// leaves behind, invisible to the process-group kill.
func TestKillTaskOrphans(t *testing.T) {
	taskDir := t.TempDir()
	cmd := exec.Command("sleep", "60")
	cmd.Dir = taskDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start the probe process: %v", err)
	}
	pid := cmd.Process.Pid

	waitForCwd(t, pid, taskDir)

	killed := killTaskOrphans(taskDir)
	if killed < 1 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatalf("killTaskOrphans(%s) killed %d, want >= 1", taskDir, killed)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatalf("orphan survived killTaskOrphans")
	} else if ws, ok := err.(*exec.ExitError); !ok || !ws.Sys().(syscall.WaitStatus).Signaled() {
		t.Fatalf("orphan exited with %v, want a signal", err)
	}
}

func waitForCwd(t *testing.T, pid int, dir string) {
	t.Helper()
	real := dir
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		real = r
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if cwd, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "cwd")); err == nil && cwd == real {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("probe process cwd never appeared under %s", dir)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
