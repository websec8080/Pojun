package server

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"sync"

	"github.com/chu0119/pojun/execpriv"
)

// Agent process privilege. The server keeps running as root, and every process
// the agent can start (Bash, the interactive shell, custom tools, stdio MCP
// servers) runs as the executor identity instead. Without this a prompt-injected
// command runs as root and reads the key files, the config and
// /proc/<server-pid>/environ with root's rights.
//
// The drop is applied to the child, never to the server: SysProcAttr.Credential
// for the processes pojun starts itself, and for the processes the Norma library
// starts (Bash, shell, MCP stdio) a shim in the same binary that drops and then
// execs the real program. See exec_shim_unix.go.

// Environment names the shims read. They carry no secret: the executor id, the
// real bash path and the executor's home directory.
const (
	envExecBash = "POJUN_EXEC_BASH"
	envExecUID  = "POJUN_EXEC_UID"
	envExecGID  = "POJUN_EXEC_GID"
	envExecHome = "POJUN_EXEC_HOME"
)

// execDropArg is the argv marker of the MCP drop shim:
// pojun __pojun-exec-drop <uid> <gid> -- <command> <args...>.
const execDropArg = "__pojun-exec-drop"

// ResolveExecPrivilege turns the configured executor uid/gid into the identity
// agent subprocesses run as. A non-positive uid disables the drop explicitly
// (0 and negative both mean "off"; the config resolver maps an absent value to
// the default 10001 before calling here). explicit reports whether the operator
// set the value: an explicit drop that cannot be applied is an error (fail
// closed); the default degrades to a log line.
func ResolveExecPrivilege(uid, gid int, explicit bool) (execpriv.Privilege, error) {
	if uid <= 0 {
		logExecOnce("[exec] agent processes keep the server's identity (exec_uid=%d): no privilege drop", uid)
		return execpriv.Privilege{}, nil
	}
	if gid <= 0 || uid > 1<<31-1 || gid > 1<<31-1 {
		return execpriv.Privilege{}, fmt.Errorf("security.exec_uid / security.exec_gid must name an unprivileged id (got uid %d, gid %d; a non-positive uid disables)", uid, gid)
	}
	p := execpriv.Privilege{Enabled: true, UID: uint32(uid), GID: uint32(gid)}
	if !execpriv.Supported() {
		return unavailable(p, explicit, "the privilege drop is not supported on this platform")
	}
	if !execpriv.ServerIsRoot() {
		return unavailable(p, explicit, "the server is not root, so it cannot start agent processes as another user")
	}
	return p, nil
}

// unavailable answers a drop that cannot be applied: an error when the operator
// asked for it, otherwise a disabled privilege with one log line that says so.
func unavailable(p execpriv.Privilege, explicit bool, why string) (execpriv.Privilege, error) {
	if explicit {
		return execpriv.Privilege{}, fmt.Errorf("agent process isolation cannot be applied: %s", why)
	}
	logExecOnce("[exec] same-uid isolation unavailable: %s; agent processes run with the server's identity", why)
	return execpriv.Privilege{}, nil
}

var execLogOnce sync.Map

// logExecOnce logs a message once per distinct text for the life of the process.
func logExecOnce(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if _, loaded := execLogOnce.LoadOrStore(msg, true); !loaded {
		log.Print(msg)
	}
}

// execIDString renders an executor id for the environment and the shim arguments.
func execIDString(id uint32) string { return strconv.FormatUint(uint64(id), 10) }

// SetupExecPrivilege prepares the state the executor needs before any agent
// process starts: its home, group-writable workspace trees (tasks/ and
// sessions/) and the Bash shim. It records the identity in the neutral execpriv
// package so ApplyCredential works from any package.
func SetupExecPrivilege(p *execpriv.Privilege, dataDir string) error {
	if !p.Enabled {
		return nil
	}
	setExecutorUmask()
	if err := prepareExecHome(p, dataDir); err != nil {
		return fmt.Errorf("prepare the executor home: %w", err)
	}
	if err := shareWorkspace(dataDir, int(p.UID), int(p.GID)); err != nil {
		return fmt.Errorf("share the agent workspace with the executor: %w", err)
	}
	execpriv.Set(*p)
	if err := InstallBashShim(*p); err != nil {
		return fmt.Errorf("install the Bash shim: %w", err)
	}
	log.Printf("[exec] agent processes run as uid %d gid %d; the task and session trees under %s are shared with that identity", p.UID, p.GID, dataDir)
	return nil
}

// execDropCommand returns the command line that runs command as the executor
// identity. The MCP stdio client starts its command with exec.Command and offers
// no credential, so the command becomes the server binary in drop mode
// (RunExecShimIfRequested).
func execDropCommand(p execpriv.Privilege, command string, args []string) (string, []string, error) {
	if !p.Enabled {
		return command, args, nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", nil, fmt.Errorf("locate the server binary for the privilege drop: %w", err)
	}
	out := []string{execDropArg, execIDString(p.UID), execIDString(p.GID), "--", command}
	return self, append(out, args...), nil
}
