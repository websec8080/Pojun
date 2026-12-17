//go:build unix

package execpriv

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestApplyCredentialDisabled(t *testing.T) {
	Set(Privilege{})
	t.Cleanup(func() { Set(Privilege{}) })

	c := exec.Command("echo", "hi")
	ApplyCredential(c)
	if c.SysProcAttr != nil && c.SysProcAttr.Credential != nil {
		t.Fatal("disabled drop must not set a credential")
	}
	if c.Env != nil {
		t.Fatal("disabled drop must not append env")
	}
}

func TestApplyCredentialEnabled(t *testing.T) {
	home := t.TempDir()
	Set(Privilege{Enabled: true, UID: 10001, GID: 10001, Home: home})
	t.Cleanup(func() { Set(Privilege{}) })

	c := exec.Command("echo", "hi")
	ApplyCredential(c)
	if c.SysProcAttr == nil || c.SysProcAttr.Credential == nil {
		t.Fatal("enabled drop must set a credential")
	}
	cred := c.SysProcAttr.Credential
	if cred.Uid != 10001 || cred.Gid != 10001 {
		t.Fatalf("credential uid/gid wrong: %+v", cred)
	}
	if len(cred.Groups) != 1 || cred.Groups[0] != 10001 {
		t.Fatalf("supplementary groups wrong: %+v", cred.Groups)
	}

	wantHome := "HOME=" + home
	wantCache := "XDG_CACHE_HOME=" + filepath.Join(home, ".cache")
	if !hasEnv(c.Env, wantHome) {
		t.Fatalf("expected %q in env, got %v", wantHome, c.Env)
	}
	if !hasEnv(c.Env, wantCache) {
		t.Fatalf("expected %q in env, got %v", wantCache, c.Env)
	}
}

func TestApplyCredentialKeepsExistingEnv(t *testing.T) {
	home := t.TempDir()
	Set(Privilege{Enabled: true, UID: 10001, GID: 10001, Home: home})
	t.Cleanup(func() { Set(Privilege{}) })

	c := exec.Command("echo", "hi")
	c.Env = []string{"FOO=bar"}
	ApplyCredential(c)
	if !hasEnv(c.Env, "FOO=bar") {
		t.Fatalf("existing env must be kept, got %v", c.Env)
	}
}

func TestDropToAlreadyDropped(t *testing.T) {
	uid, gid := os.Getuid(), os.Getgid()
	if err := DropTo(uid, gid); err != nil {
		t.Fatalf("dropping to the current identity must be a no-op: %v", err)
	}
}

func hasEnv(env []string, want string) bool {
	for _, kv := range env {
		if kv == want {
			return true
		}
	}
	return false
}
