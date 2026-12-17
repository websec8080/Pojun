package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExecIdentityDefaults(t *testing.T) {
	t.Setenv("POJUN_CONFIG", filepath.Join(t.TempDir(), "nope.json"))
	t.Setenv("POJUN_EXEC_UID", "")
	t.Setenv("POJUN_EXEC_GID", "")
	uid, gid, explicit := ExecIdentity()
	if uid != DefaultExecUID || gid != DefaultExecGID || explicit {
		t.Fatalf("defaults: got uid=%d gid=%d explicit=%v, want %d/%d/false", uid, gid, explicit, DefaultExecUID, DefaultExecGID)
	}
}

func TestExecIdentityEnvOverride(t *testing.T) {
	t.Setenv("POJUN_CONFIG", filepath.Join(t.TempDir(), "nope.json"))
	t.Setenv("POJUN_EXEC_UID", "2000")
	t.Setenv("POJUN_EXEC_GID", "3000")
	uid, gid, explicit := ExecIdentity()
	if uid != 2000 || gid != 3000 || !explicit {
		t.Fatalf("env override: got uid=%d gid=%d explicit=%v", uid, gid, explicit)
	}
}

func TestExecIdentityEnvDisable(t *testing.T) {
	t.Setenv("POJUN_CONFIG", filepath.Join(t.TempDir(), "nope.json"))
	t.Setenv("POJUN_EXEC_UID", "0")
	t.Setenv("POJUN_EXEC_GID", "")
	uid, gid, explicit := ExecIdentity()
	if uid != 0 || gid != DefaultExecGID || !explicit {
		t.Fatalf("env disable: got uid=%d gid=%d explicit=%v, want uid=0", uid, gid, explicit)
	}
}

func TestExecIdentityConfigFile(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"security":{"exec_uid":4001,"exec_gid":4002}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POJUN_CONFIG", cfg)
	t.Setenv("POJUN_EXEC_UID", "")
	t.Setenv("POJUN_EXEC_GID", "")
	uid, gid, explicit := ExecIdentity()
	if uid != 4001 || gid != 4002 || !explicit {
		t.Fatalf("config file: got uid=%d gid=%d explicit=%v", uid, gid, explicit)
	}
}

func TestExecIdentityEnvWinsOverConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"security":{"exec_uid":4001,"exec_gid":4002}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POJUN_CONFIG", cfg)
	t.Setenv("POJUN_EXEC_UID", "5555")
	t.Setenv("POJUN_EXEC_GID", "")
	uid, gid, _ := ExecIdentity()
	if uid != 5555 || gid != 4002 {
		t.Fatalf("env should win over config for uid only: got uid=%d gid=%d", uid, gid)
	}
}

func TestAllowUnisolated(t *testing.T) {
	t.Setenv("POJUN_ALLOW_UNISOLATED", "")
	t.Setenv("POJUN_CONFIG", filepath.Join(t.TempDir(), "nope.json"))
	if AllowUnisolated() {
		t.Fatal("default should be false")
	}

	t.Setenv("POJUN_ALLOW_UNISOLATED", "1")
	if !AllowUnisolated() {
		t.Fatal("env=1 should enable")
	}

	t.Setenv("POJUN_ALLOW_UNISOLATED", "0")
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"security":{"allow_unisolated":true}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POJUN_CONFIG", cfg)
	if !AllowUnisolated() {
		t.Fatal("config allow_unisolated:true should enable")
	}
}
