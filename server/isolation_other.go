//go:build !unix

package server

import (
	"errors"

	"github.com/chu0119/pojun/execpriv"
)

// IsolationSelfTest fails: agent processes cannot run as another identity on
// this platform, so they are never isolated from the server. EnforceIsolation
// degrades rather than fails the start off unix.
func IsolationSelfTest(p execpriv.Privilege, t IsolationTargets) error {
	return errors.New("agent process isolation is not supported on this platform")
}
