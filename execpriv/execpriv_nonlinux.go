//go:build unix && !linux

package execpriv

import "errors"

// PR_SET_NO_NEW_PRIVS is Linux only. The privilege drop is still applied on
// other unix systems (SysProcAttr.Credential works there), but the no-new-privs
// hardening is not available, so SetNoNewPrivileges fails closed.

var errNoNewPrivsUnsupported = errors.New("no_new_privs: PR_SET_NO_NEW_PRIVS is not supported on this platform")

func SetNoNewPrivileges() error { return errNoNewPrivsUnsupported }
