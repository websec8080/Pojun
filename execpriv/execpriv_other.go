//go:build !unix

package execpriv

import (
	"errors"
	"os/exec"
)

// Without unix credentials the privilege drop cannot be applied. These stubs
// keep the package compiling on non-unix platforms; the functions that would
// act on an enabled drop fail closed.

var errExecUnsupported = errors.New("agent process isolation is not supported on this platform")

func Supported() bool { return false }

func ServerIsRoot() bool { return false }

func ApplyCredential(c *exec.Cmd) {}

func DropTo(uid, gid int) error { return errExecUnsupported }

func SetNoNewPrivileges() error { return errExecUnsupported }
