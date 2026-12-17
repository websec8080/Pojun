//go:build unix

package execpriv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// Supported reports whether the platform can drop process privileges at all.
func Supported() bool { return true }

// ServerIsRoot reports whether the current process is root. The drop is only
// possible when the server is root: it cannot setuid to another identity
// otherwise.
func ServerIsRoot() bool { return os.Geteuid() == 0 }

// ApplyCredential runs c as the executor identity via SysProcAttr.Credential.
// Call it after c.Env is set: it appends HOME and XDG_CACHE_HOME pointing at
// the executor home so the dropped process does not write under the server's
// home. It is a no-op when the drop is disabled.
func ApplyCredential(c *exec.Cmd) {
	p := Current()
	if !p.Enabled {
		return
	}
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.Credential = &syscall.Credential{Uid: p.UID, Gid: p.GID, Groups: []uint32{p.GID}}
	if p.Home != "" {
		if c.Env == nil {
			c.Env = os.Environ()
		}
		// Later entries win in exec.Cmd, so these override any inherited HOME.
		c.Env = append(c.Env, "HOME="+p.Home, "XDG_CACHE_HOME="+filepath.Join(p.Home, ".cache"))
	}
}

// DropTo switches the calling process to uid and gid for good: supplementary
// groups, gid and uid all change, and the result is checked. A process already
// running as the executor passes straight through.
func DropTo(uid, gid int) error {
	if os.Getuid() == uid && os.Getgid() == gid {
		return nil
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("cannot switch to uid %d: the process is not root", uid)
	}
	if err := syscall.Setgroups([]int{gid}); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("setgid %d: %w", gid, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("setuid %d: %w", uid, err)
	}
	if os.Getuid() != uid || os.Geteuid() != uid || os.Getgid() != gid {
		return fmt.Errorf("privilege drop to %d:%d did not take effect", uid, gid)
	}
	return nil
}
