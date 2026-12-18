//go:build linux

package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// killTaskOrphans kills processes whose current working directory lies under
// taskDir but that the process-group sweep missed: a double-forked, setsid'd or
// nohup'd child that detached from its job's process group survives
// jobKillGroup. /proc/<pid>/cwd names the directory each live process sits in,
// so anything still working inside the task tree is an orphan of this task and
// is reaped here.
//
// The walk is read-only and best-effort; pid 1 and the server itself are never
// candidates. Returns the number of processes signalled.
func killTaskOrphans(taskDir string) int {
	if strings.TrimSpace(taskDir) == "" {
		return 0
	}
	taskDir = filepath.Clean(taskDir)
	if real, err := filepath.EvalSymlinks(taskDir); err == nil {
		taskDir = real
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	self := os.Getpid()
	killed := 0
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		cwd, err := os.Readlink(filepath.Join("/proc", e.Name(), "cwd"))
		if err != nil {
			continue
		}
		if !pathUnderDir(cwd, taskDir) {
			continue
		}
		if err := syscall.Kill(pid, syscall.SIGKILL); err == nil {
			killed++
		}
	}
	return killed
}

// pathUnderDir reports whether path is dir itself or lies under dir, compared
// lexically on cleaned paths.
func pathUnderDir(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}
