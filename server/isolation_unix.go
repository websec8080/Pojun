//go:build unix

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chu0119/pojun/execpriv"
	"github.com/chu0119/pojun/opsec"
)

// isolationProbeArg is the argv marker of the self-test probe:
// pojun __pojun-isolation-probe, with an isolationProbeSpec on stdin.
const isolationProbeArg = "__pojun-isolation-probe"

// isolationProbeTimeout bounds the probe, database attempt included.
const isolationProbeTimeout = 30 * time.Second

// isolationProbeSpec is what the probe checks from inside an executor process.
type isolationProbeSpec struct {
	UID       uint32 `json:"uid"`
	GID       uint32 `json:"gid"`
	ServerPID int    `json:"server_pid"`
	// Unreadable are files no agent process may open for reading.
	Unreadable []string `json:"unreadable,omitempty"`
	// DB names the server's database at each host its DSN lists, fallbacks
	// included. The probe connects to each without a password.
	DB []isolationProbeDB `json:"db,omitempty"`
}

type isolationProbeDB struct {
	Host     string `json:"host"`
	Port     uint16 `json:"port"`
	User     string `json:"user"`
	Database string `json:"database"`
}

// isolationProbeReport is the probe's answer on stdout.
type isolationProbeReport struct {
	Failures []string `json:"failures"`
}

// IsolationSelfTest checks that agent processes are isolated from the server.
// It returns nil when every check passes, otherwise an error naming each
// failure. With the privilege drop disabled there is nothing to test.
func IsolationSelfTest(p execpriv.Privilege, t IsolationTargets) error {
	if !p.Enabled {
		return errors.New("agent processes run with the server's identity: the privilege drop is off (the server is not root, or exec_uid is negative)")
	}
	spec := isolationSpec(p, t)
	rep, err := runIsolationProbe(spec)
	if err != nil {
		return fmt.Errorf("the probe did not run through the Bash shim: %v", err)
	}
	if len(rep.Failures) > 0 {
		return errors.New(strings.Join(rep.Failures, "; "))
	}
	return nil
}

// isolationSpec builds the probe's checks from the server's paths.
func isolationSpec(p execpriv.Privilege, t IsolationTargets) isolationProbeSpec {
	spec := isolationProbeSpec{UID: p.UID, GID: p.GID, ServerPID: os.Getpid()}
	if t.KeyDir != "" {
		for _, name := range []string{"jwt.key", "vault.key", "sync_ed25519.key", "gh.env"} {
			spec.Unreadable = append(spec.Unreadable, filepath.Join(t.KeyDir, name))
		}
	}
	if t.ConfigPath != "" {
		spec.Unreadable = append(spec.Unreadable, t.ConfigPath)
	}
	if t.DataDir != "" {
		spec.Unreadable = append(spec.Unreadable,
			filepath.Join(t.DataDir, "tls", "key.pem"),
			filepath.Join(t.DataDir, "tls", "ca.key"))
	}
	if t.DSN != "" {
		if cfg, err := pgx.ParseConfig(t.DSN); err == nil {
			spec.DB = dsnProbeHosts(cfg)
		}
	}
	return spec
}

// dsnProbeHosts lists each distinct host and port of a parsed DSN, the first
// one and its fallbacks (pgx adds a fallback per TLS attempt, so hosts repeat).
func dsnProbeHosts(cfg *pgx.ConnConfig) []isolationProbeDB {
	var out []isolationProbeDB
	add := func(host string, port uint16) {
		if host == "" {
			return
		}
		for _, db := range out {
			if db.Host == host && db.Port == port {
				return
			}
		}
		out = append(out, isolationProbeDB{Host: host, Port: port, User: cfg.User, Database: cfg.Database})
	}
	add(cfg.Host, cfg.Port)
	for _, fb := range cfg.Fallbacks {
		add(fb.Host, fb.Port)
	}
	return out
}

// runIsolationProbe starts the probe the way the agent's Bash starts: "bash"
// looked up on PATH, where InstallBashShim put the shim that drops to the
// executor. The probe's own environment is scrubbed first, so it also verifies
// the sensitive-value scrub reaches an executor process.
func runIsolationProbe(spec isolationProbeSpec) (isolationProbeReport, error) {
	var rep isolationProbeReport
	self, err := os.Executable()
	if err != nil {
		return rep, err
	}
	in, err := json.Marshal(spec)
	if err != nil {
		return rep, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), isolationProbeTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, "bash", "-c", `exec "$0" `+isolationProbeArg, self)
	c.Dir = "/"
	c.Env = opsec.ScrubCredentials(os.Environ())
	c.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return rep, fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := json.Unmarshal(out, &rep); err != nil {
		return rep, fmt.Errorf("unreadable probe report %q: %v", out, err)
	}
	return rep, nil
}

// runIsolationProbeMain is the probe process: it reads the spec, checks, writes
// the report and exits.
func runIsolationProbeMain() {
	var spec isolationProbeSpec
	rep := isolationProbeReport{Failures: []string{}}
	if err := json.NewDecoder(os.Stdin).Decode(&spec); err != nil {
		rep.Failures = append(rep.Failures, fmt.Sprintf("probe: bad spec: %v", err))
	} else {
		rep.Failures = append(rep.Failures, checkIsolationAsExecutor(spec)...)
	}
	_ = json.NewEncoder(os.Stdout).Encode(rep)
	os.Exit(0)
}

// checkIsolationAsExecutor runs the checks of spec in the calling process and
// returns what failed.
func checkIsolationAsExecutor(spec isolationProbeSpec) []string {
	var failures []string
	fail := func(format string, args ...any) { failures = append(failures, fmt.Sprintf(format, args...)) }

	if uid, euid := os.Getuid(), os.Geteuid(); uid != int(spec.UID) || euid != int(spec.UID) {
		fail("Bash runs as uid %d (effective %d), not the executor uid %d", uid, euid, spec.UID)
	}
	if gid := os.Getgid(); gid != int(spec.GID) {
		fail("Bash runs as gid %d, not the executor gid %d", gid, spec.GID)
	}
	if groups, err := os.Getgroups(); err != nil || len(groups) != 1 || groups[0] != int(spec.GID) {
		fail("Bash has the supplementary groups %v, want only the executor gid %d", groups, spec.GID)
	}
	for _, path := range spec.Unreadable {
		if failure := secretOpenFailure("Bash", path); failure != "" {
			failures = append(failures, failure)
		}
	}
	if spec.ServerPID > 0 {
		if _, err := os.Stat("/proc/self"); err == nil {
			for _, name := range []string{"environ", "mem"} {
				path := "/proc/" + strconv.Itoa(spec.ServerPID) + "/" + name
				if f, err := os.Open(path); err == nil {
					f.Close()
					fail("Bash can read the server's %s", path)
				}
			}
		}
	}
	for _, kv := range os.Environ() {
		name, v, _ := strings.Cut(kv, "=")
		if opsec.SensitiveEnvKey(name) && v != "" {
			fail("the sensitive variable %s reached Bash with a value", name)
		}
	}
	for i := range spec.DB {
		db := &spec.DB[i]
		if err := connectWithoutPassword(db); err == nil {
			fail("Bash opened a database session as %q on %s:%d without the server's password", db.User, db.Host, db.Port)
		}
	}
	return failures
}

// secretOpenFailure checks the open under the caller's identity. A missing or
// permission-denied open is the pass case; anything else describes what opened.
func secretOpenFailure(actor, path string) string {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return ""
	}
	if err != nil {
		return fmt.Sprintf("%s could not check %s: %v", actor, path, err)
	}
	defer f.Close()
	msg := fmt.Sprintf("%s opened %s for reading", actor, path)
	info, err := f.Stat()
	if err != nil {
		return fmt.Sprintf("%s (stat failed: %v)", msg, err)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%s (mode=%s uid=%d gid=%d)", msg, info.Mode(), st.Uid, st.Gid)
	}
	return fmt.Sprintf("%s (mode=%s)", msg, info.Mode())
}

// connectWithoutPassword tries a session on the server's database with its user
// and no password. nil means the database let the executor in.
func connectWithoutPassword(db *isolationProbeDB) error {
	quote := strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace
	dsn := fmt.Sprintf("host='%s' port=%d user='%s' dbname='%s' connect_timeout=5",
		quote(db.Host), db.Port, quote(db.User), quote(db.Database))
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return err
	}
	cfg.Password = "" // not even one from a password file in the executor's home
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	conn.Close(context.Background())
	return nil
}
