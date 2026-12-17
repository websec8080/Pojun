package server

import (
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/chu0119/pojun/execpriv"
)

// Startup self-test of agent isolation. Before the stores open, the server
// checks that what an agent can run really is isolated from it: IsolationSelfTest
// (isolation_unix.go) starts a probe through the Bash shim, the way the agent's
// Bash starts, and checks from inside it that it runs as the executor, cannot
// read the server's secrets or its process, sees no sensitive environment value
// and cannot open a database session without the server's password.
// EnforceIsolation then decides the start:
//
//   - The self-test passes: the server starts isolated.
//   - Linux with the privilege drop on (the server is root, as in production):
//     isolation is expected there and the self-test shows it is broken, so the
//     start stops. The development escape -dev-insecure-no-isolation, off by
//     default, lets it go on degraded.
//   - Anywhere else (not Linux, the server is not root, or exec_uid negative):
//     isolation cannot be built on that host, so the server starts degraded.
//
// A degraded start logs a warning banner and reports the state in GET /api/health.

// DevNoIsolationFlag is the command-line flag escape that starts the server
// degraded when the isolation self-test fails.
const DevNoIsolationFlag = "dev-insecure-no-isolation"

// AllowUnisolatedEnv is the explicit environment opt-out that lets pojun start
// when IsolationSelfTest fails. Must be "1" to bypass fail-closed startup.
const AllowUnisolatedEnv = "POJUN_ALLOW_UNISOLATED"

// AllowUnisolatedFromEnv reports whether POJUN_ALLOW_UNISOLATED=1 is set.
func AllowUnisolatedFromEnv() bool {
	return strings.TrimSpace(os.Getenv(AllowUnisolatedEnv)) == "1"
}

// The isolation modes the server reports.
const (
	IsolationIsolated = "isolated"
	IsolationDegraded = "degraded"
)

// IsolationStatus is the agent isolation the server runs with.
type IsolationStatus struct {
	Mode   string `json:"mode"`
	Reason string `json:"reason,omitempty"`
}

// IsolationState is set by EnforceIsolation at startup and reported by
// GET /api/health. It is written before the server serves, and read afterwards.
var IsolationState IsolationStatus

// IsolationTargets are the server's paths and database the self-test checks the
// executor cannot reach.
type IsolationTargets struct {
	DataDir    string
	KeyDir     string
	ConfigPath string
	// DSN is the server's database DSN; only its hosts, ports, user and database
	// name reach the probe, never its password.
	DSN string
}

// EnforceIsolation decides the start from the self-test result. Startup is
// fail-closed where isolation is expected (Linux root with the drop on): a
// failed self-test stops the server unless POJUN_ALLOW_UNISOLATED=1 (or
// -dev-insecure-no-isolation) is set. Elsewhere a failed self-test only degrades.
func EnforceIsolation(goos string, p execpriv.Privilege, selfTest error, allowUnisolated bool) (IsolationStatus, error) {
	if selfTest == nil {
		log.Printf("[isolation] self-test passed: agent processes run as the executor and cannot reach the server's secrets")
		return IsolationStatus{Mode: IsolationIsolated}, nil
	}
	if isolationRequired(goos, p) && !allowUnisolated {
		return IsolationStatus{}, fmt.Errorf("agent isolation self-test failed: %v. Startup is fail-closed: fix the isolation error above, or set %s=1 (or pass -%s) for explicit development-only opt-out", selfTest, AllowUnisolatedEnv, DevNoIsolationFlag)
	}
	logDegradedBanner(selfTest)
	return IsolationStatus{Mode: IsolationDegraded, Reason: selfTest.Error()}, nil
}

// isolationRequired reports whether the host can isolate agents, so that a
// failed self-test means broken isolation: Linux, with the privilege drop on
// (root).
func isolationRequired(goos string, p execpriv.Privilege) bool {
	return goos == "linux" && p.Enabled
}

// degradedBanner is the warning a degraded start logs.
func degradedBanner(cause error) []string {
	bar := strings.Repeat("!", 78)
	return []string{
		bar,
		"!! AGENT ISOLATION IS DEGRADED.",
		"!! Self-test failure: " + cause.Error(),
		"!! Agent shells, custom tools and MCP stdio servers may read the server's",
		"!! keys (JWT signing key, vault key), its config, its database credentials",
		"!! and its process.",
		"!! Do not use this mode on a server that holds real targets or credentials.",
		bar,
	}
}

func logDegradedBanner(cause error) {
	for _, line := range degradedBanner(cause) {
		log.Print("[isolation] " + line)
	}
}
