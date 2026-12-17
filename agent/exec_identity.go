package agent

import (
	"os"
)

// execIdentity is the uid/gid the agent's bash subprocesses run under. The zero
// value (gid 0) means the drop is off and directories keep the server's
// identity, which is the pre-isolation behavior. Set once at startup by the
// server before any agent process starts.
var execIdentity struct {
	uid, gid int
}

// SetExecIdentity records the identity the agent's bash subprocesses run under.
// When gid is non-zero, run and session directories are created so that
// identity owns them (the dropped bash must be able to write its own working
// directory and the files the in-process tools wrote there).
func SetExecIdentity(uid, gid int) { execIdentity.uid, execIdentity.gid = uid, gid }

// makeWritableDir creates dir and, when the executor identity is set, gives it
// to the executor (uid:gid, 0775 setgid) so new entries keep the group and stay
// writable by the executor.
func makeWritableDir(dir string) {
	_ = os.MkdirAll(dir, 0o775)
	if execIdentity.gid == 0 {
		return
	}
	_ = os.Chown(dir, execIdentity.uid, execIdentity.gid)
	_ = os.Chmod(dir, 0o775|os.ModeSetgid)
}
