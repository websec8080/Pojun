// Package execpriv holds the process-privilege primitive the platform uses to
// keep agent subprocesses from running with the server's identity. It is a
// tiny, dependency-free package so that every package that spawns an agent
// process (server, agent, vulnintel) can apply the same drop without an import
// cycle.
package execpriv

// Default executor identity. It is a numeric id, not a system account: the
// kernel accepts any uid. The server resolves the effective values from
// config (security.exec_uid / security.exec_gid) or these defaults.
const (
	DefaultExecUID = 10001
	DefaultExecGID = 10001
)

// Privilege is the identity agent subprocesses run under. The zero value is
// disabled: children keep the server's identity, which is the pre-isolation
// behavior.
type Privilege struct {
	Enabled bool
	UID     uint32
	GID     uint32
	// Home is the executor's home directory, created and owned by the executor
	// before Set. When set, ApplyCredential points HOME and XDG_CACHE_HOME at it
	// so tools that write caches under $HOME do not fail writing to the server's
	// (root's) home.
	Home string
}

// current is the process-wide privilege, set once at startup before any agent
// process can start. It is only written by Set during single-threaded boot and
// read afterwards.
var current Privilege

// Set records the executor identity for the rest of the process.
func Set(p Privilege) { current = p }

// Current returns the configured executor identity.
func Current() Privilege { return current }

// Enabled reports whether the privilege drop is active.
func Enabled() bool { return current.Enabled }
