//go:build unix

package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/chu0119/pojun/execpriv"
)

// execHomeDir is the executor's home under the data directory. The server's HOME
// is not writable by the executor, so tool caches (npm, go, pip, Playwright)
// would fail there.
const execHomeDir = "exec-home"

// setExecutorUmask makes files and directories the server creates from here on
// group-writable, so entries the server writes inside a setgid run directory
// stay writable by the executor.
func setExecutorUmask() { syscall.Umask(0o002) }

// prepareExecHome creates the executor's home, owned by the executor, and
// records its path for the shims and ApplyCredential.
func prepareExecHome(p *execpriv.Privilege, dataDir string) error {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	home := filepath.Join(abs, execHomeDir)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(home)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", home)
	}
	if err := os.Lchown(home, int(p.UID), int(p.GID)); err != nil {
		return err
	}
	if err := os.Chmod(home, 0o700); err != nil {
		return err
	}
	p.Home = home
	return os.Setenv(envExecHome, home)
}

// shareWorkspace gives the executor read/write access to the task and session
// trees, so the dropped bash subprocess can write its working directory and
// modify the files the in-process agent tools wrote there. Only these two trees
// are shared; the rest of the data directory stays root-only.
//
// The walk is a migration, not a per-boot duty: after it has run once for a given
// identity, the task and session trees are already executor-writable and the
// marker records that. New directories created at runtime are made writable by
// makeWritableDir, and new files inherit the executor's group and umask 002, so
// skipping the walk on later boots is safe. The marker is only an optimization:
// a missing, mismatched or unwritable marker simply means the walk runs again.
func shareWorkspace(dataDir string, uid, gid int) error {
	marker := filepath.Join(dataDir, "exec-shared.marker")
	if markerMatches(marker, uid, gid) {
		return nil
	}
	for _, sub := range []string{"tasks", "sessions"} {
		root := filepath.Join(dataDir, sub)
		if err := os.MkdirAll(root, 0o755); err != nil {
			return err
		}
		if err := shareTree(root, uid, gid); err != nil {
			return err
		}
	}
	if err := writeMarker(marker, uid, gid); err != nil {
		log.Printf("[exec] could not write the workspace-share marker %s: %v", marker, err)
	}
	return nil
}

// markerMatches reports whether the workspace-share marker records the same
// identity, in which case the trees are already shared and the walk can be skipped.
func markerMatches(path string, uid, gid int) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(b)) == fmt.Sprintf("%d:%d", uid, gid)
}

// writeMarker records the identity the workspace was last shared for.
func writeMarker(path string, uid, gid int) error {
	return os.WriteFile(path, []byte(fmt.Sprintf("%d:%d\n", uid, gid)), 0o644)
}

// shareTree walks root and gives the executor identity ownership of every entry:
// directories become 0775 setgid (new children inherit the group), files 0664.
// A symlink is chowned without being followed. Best-effort per entry.
//
// The walk runs on every startup, so entries that already have the right owner
// and mode are skipped: WalkDir's DirEntry carries the lstat result, so the check
// costs no extra syscall and a large task tree is a no-op after the first chown
// instead of re-issuing chown/chmod for every file on every boot.
func shareTree(root string, uid, gid int) error {
	u, g := uint32(uid), uint32(gid)
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil // entry vanished during the walk; next startup re-checks it
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			// Ownership can't be inspected here; fall back to unconditional best-effort.
			if d.Type()&fs.ModeSymlink != 0 {
				_ = os.Lchown(path, uid, gid)
			} else {
				_ = os.Chown(path, uid, gid)
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if st.Uid == u && st.Gid == g {
				return nil
			}
			_ = os.Lchown(path, uid, gid)
			return nil
		}
		wantOwner := st.Uid == u && st.Gid == g
		if d.IsDir() {
			if !wantOwner {
				_ = os.Chown(path, uid, gid)
			}
			if m := info.Mode(); m.Perm() != 0o775 || m&fs.ModeSetgid == 0 {
				_ = os.Chmod(path, 0o775|os.ModeSetgid)
			}
		} else {
			if !wantOwner {
				_ = os.Chown(path, uid, gid)
			}
			if info.Mode().Perm() != 0o664 {
				_ = os.Chmod(path, 0o664)
			}
		}
		return nil
	})
}

// InstallBashShim makes the Bash tool, the interactive shell and background
// tasks run as the executor. Norma starts them with exec.Command("bash"), which
// takes no credential, so a symlink named bash to this binary is placed first on
// PATH. The shim (RunExecShimIfRequested) drops to the executor identity and
// execs the real bash, keeping the PID and process group Norma tracks.
func InstallBashShim(p execpriv.Privilege) error {
	if !p.Enabled {
		return nil
	}
	realBash, err := exec.LookPath("bash")
	if err != nil {
		return fmt.Errorf("bash is needed for the agent shell: %w", err)
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate the server binary: %w", err)
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return fmt.Errorf("resolve the server binary: %w", err)
	}
	dir, err := os.MkdirTemp("", "pojun-exec-")
	if err != nil {
		return fmt.Errorf("create the shim directory: %w", err)
	}
	// Root-owned and traversable: the executor can run the shim, cannot change it.
	if err := os.Chmod(dir, 0o755); err != nil {
		return err
	}
	if err := os.Symlink(self, filepath.Join(dir, "bash")); err != nil {
		return fmt.Errorf("create the bash shim: %w", err)
	}
	if err := os.Setenv(envExecBash, realBash); err != nil {
		return err
	}
	if err := os.Setenv(envExecUID, execIDString(p.UID)); err != nil {
		return err
	}
	if err := os.Setenv(envExecGID, execIDString(p.GID)); err != nil {
		return err
	}
	return os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// RunExecShimIfRequested makes the process a privilege-drop shim when it was
// started as one: as bash through the PATH shim, or as pojun __pojun-exec-drop
// for an MCP stdio command; or the isolation self-test probe (isolation_unix.go).
// It exits or execs the target; it returns only for an ordinary start.
func RunExecShimIfRequested(argv []string) {
	if len(argv) == 0 {
		return
	}
	if filepath.Base(argv[0]) == "bash" && os.Getenv(envExecBash) != "" {
		runBashShim(argv)
	}
	if len(argv) >= 2 && argv[1] == execDropArg {
		runDropShim(argv[2:])
	}
	if len(argv) >= 2 && argv[1] == isolationProbeArg {
		runIsolationProbeMain()
	}
}

func runBashShim(argv []string) {
	// PR_SET_NO_NEW_PRIVS is per thread, so the thread that sets it must be the
	// one that execs. The lock is never released: the process is replaced by exec.
	runtime.LockOSThread()
	uid, gid, err := execIDsFromEnv()
	if err != nil {
		shimFail(err)
	}
	if err := enterExecutor(uid, gid); err != nil {
		shimFail(err)
	}
	// The Bash env was scrubbed by the caller (Norma's withEnv), so it passes
	// through unchanged.
	shimExec(os.Getenv(envExecBash), argv, os.Environ())
}

// runDropShim handles: <uid> <gid> -- <command> <args...>.
func runDropShim(args []string) {
	runtime.LockOSThread() // same reason as runBashShim: the flag is per thread
	if len(args) < 3 || args[2] != "--" {
		shimFail(errors.New("drop shim needs <uid> <gid> -- <command> [args]"))
	}
	uid, errU := strconv.Atoi(args[0])
	gid, errG := strconv.Atoi(args[1])
	if errU != nil || errG != nil || len(args) < 4 {
		shimFail(errors.New("drop shim: malformed identity or command"))
	}
	command := args[3]
	target := command
	if !strings.Contains(command, "/") {
		resolved, err := exec.LookPath(command)
		if err != nil {
			shimFail(fmt.Errorf("command %q: %w", command, err))
		}
		target = resolved
	}
	if err := enterExecutor(uid, gid); err != nil {
		shimFail(err)
	}
	shimExec(target, args[3:], dropShimServerSecrets(os.Environ()))
}

// enterExecutor drops to uid and gid. PR_SET_NO_NEW_PRIVS is set first (Linux
// only; it is the thread-local hardening against setuid re-escalation), then
// HOME and XDG_CACHE_HOME move to the executor's home, then the identity is
// switched for good, then the write-only Landlock policy is applied (Linux
// only, keyed on the working directory).
func enterExecutor(uid, gid int) error {
	if err := execpriv.SetNoNewPrivileges(); err != nil && runtime.GOOS == "linux" {
		return fmt.Errorf("no_new_privs must be set before the executor identity is applied: %w", err)
	}
	if home := os.Getenv(envExecHome); home != "" {
		if err := os.Setenv("HOME", home); err != nil {
			return err
		}
		if err := os.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache")); err != nil {
			return err
		}
	}
	if err := execpriv.DropTo(uid, gid); err != nil {
		return err
	}
	confineWrites()
	return nil
}

func execIDsFromEnv() (int, int, error) {
	uid, errU := strconv.Atoi(os.Getenv(envExecUID))
	gid, errG := strconv.Atoi(os.Getenv(envExecGID))
	if errU != nil || errG != nil {
		return 0, 0, errors.New("executor identity missing from the environment")
	}
	return uid, gid, nil
}

// dropShimServerSecrets removes the platform's own DB/vault/JWT credentials from
// the environment a drop-shim child inherits. It is deliberately narrower than
// opsec.SensitiveEnvKey: the user's MCP env (GITHUB_TOKEN, *_API_KEY, ...) is the
// MCP server's own credential and must pass through, while the server's database
// and key material must never reach a third-party process.
func dropShimServerSecrets(env []string) []string {
	var out []string
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(key) {
		case "POJUN_PG_DSN", "POJUN_VAULT_KEY", "POJUN_JWT_KEY", "PGPASSWORD", "DATABASE_URL":
			continue
		}
		out = append(out, kv)
	}
	return out
}

// shimExec replaces the process with target under env. It returns only on
// failure, and then the shim stops: a command must never run with the server's
// identity by mistake.
func shimExec(target string, argv, env []string) {
	err := syscall.Exec(target, argv, env)
	shimFail(fmt.Errorf("exec %s: %w", target, err))
}

func shimFail(err error) {
	fmt.Fprintf(os.Stderr, "pojun: agent process not started: %v\n", err)
	os.Exit(126)
}
