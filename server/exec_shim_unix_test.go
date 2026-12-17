//go:build unix

package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDropShimServerSecrets(t *testing.T) {
	in := []string{
		"PATH=/usr/bin",
		"GITHUB_TOKEN=ghp_user_token",
		"POJUN_PG_DSN=postgres://secret",
		"POJUN_VAULT_KEY=deadbeef",
		"POJUN_JWT_KEY=abc",
		"PGPASSWORD=hunter2",
		"DATABASE_URL=postgres://db",
		"pojun_pg_dsn=lowercase",
		"OPENAI_API_KEY=sk-user",
		"HOME=/root",
	}
	out := dropShimServerSecrets(in)

	kept := []string{"PATH=/usr/bin", "GITHUB_TOKEN=ghp_user_token", "OPENAI_API_KEY=sk-user", "HOME=/root"}
	for _, want := range kept {
		if !hasEntry(out, want) {
			t.Fatalf("expected to keep %q, got %v", want, out)
		}
	}

	banned := []string{"POJUN_PG_DSN", "POJUN_VAULT_KEY", "POJUN_JWT_KEY", "PGPASSWORD", "DATABASE_URL"}
	for _, kv := range out {
		key, _, _ := strings.Cut(kv, "=")
		for _, b := range banned {
			if strings.EqualFold(key, b) {
				t.Fatalf("should have removed server secret %q", kv)
			}
		}
	}

	if len(out) != 4 {
		t.Fatalf("got %d entries, want 4: %v", len(out), out)
	}
}

func hasEntry(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestShareTreeIdempotent(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(root, "f.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Use the current identity so the test is deterministic under root and non-root:
	// chown to self is a no-op, chmod still runs and is observable.
	uid, gid := os.Getuid(), os.Getgid()
	if err := shareTree(root, uid, gid); err != nil {
		t.Fatalf("first walk: %v", err)
	}
	if err := shareTree(root, uid, gid); err != nil {
		t.Fatalf("second walk (idempotent): %v", err)
	}

	fi, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o664 {
		t.Fatalf("file mode = %v, want 0664", fi.Mode().Perm())
	}
	di, err := os.Stat(sub)
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != 0o775 || di.Mode()&os.ModeSetgid == 0 {
		t.Fatalf("dir mode = %v, want 0775 setgid", di.Mode())
	}
}

func TestMarkerMatches(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "exec-shared.marker")

	if markerMatches(marker, 10001, 10001) {
		t.Fatal("missing marker should not match")
	}
	if err := writeMarker(marker, 10001, 10001); err != nil {
		t.Fatal(err)
	}
	if !markerMatches(marker, 10001, 10001) {
		t.Fatal("written marker should match")
	}
	if markerMatches(marker, 10001, 20002) {
		t.Fatal("different gid should not match")
	}
	if err := os.WriteFile(marker, []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if markerMatches(marker, 10001, 10001) {
		t.Fatal("garbage marker should not match")
	}
}

func TestShareWorkspaceWritesMarker(t *testing.T) {
	dataDir := t.TempDir()
	uid, gid := os.Getuid(), os.Getgid()

	marker := filepath.Join(dataDir, "exec-shared.marker")
	if err := shareWorkspace(dataDir, uid, gid); err != nil {
		t.Fatalf("first shareWorkspace: %v", err)
	}
	if !markerMatches(marker, uid, gid) {
		t.Fatalf("marker not written after first shareWorkspace")
	}

	// Same identity skips; a different gid invalidates the marker and walks again.
	if err := shareWorkspace(dataDir, uid, gid); err != nil {
		t.Fatalf("second shareWorkspace: %v", err)
	}
	if err := shareWorkspace(dataDir, uid, gid+1); err != nil {
		t.Fatalf("shareWorkspace with different gid: %v", err)
	}
	if !markerMatches(marker, uid, gid+1) {
		t.Fatalf("marker should now record the new identity")
	}
}
