//go:build unix

package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDsnProbeHosts(t *testing.T) {
	cfg, err := pgx.ParseConfig("postgres://user:secret@10.0.0.1:5433/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	got := dsnProbeHosts(cfg)
	if len(got) != 1 || got[0].Host != "10.0.0.1" || got[0].Port != 5433 || got[0].User != "user" || got[0].Database != "db" {
		t.Fatalf("single host: got %+v", got)
	}
}

func TestDsnProbeHostsDedup(t *testing.T) {
	cfg, err := pgx.ParseConfig("postgres://user@host1:5432/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Fallbacks = []*pgconn.FallbackConfig{
		{Host: "host1", Port: 5432}, // duplicate of primary
		{Host: "host2", Port: 5432},
	}
	got := dsnProbeHosts(cfg)
	if len(got) != 2 {
		t.Fatalf("dedup: got %+v", got)
	}
	if got[0].Host != "host1" || got[1].Host != "host2" {
		t.Fatalf("order: got %+v", got)
	}
}

func TestSecretOpenFailure(t *testing.T) {
	// A missing path is the pass case (nothing the executor could read).
	if got := secretOpenFailure("probe", filepath.Join(t.TempDir(), "does-not-exist")); got != "" {
		t.Fatalf("missing file should pass, got %q", got)
	}

	// A readable file must be reported as opened.
	f, err := os.CreateTemp(t.TempDir(), "secret")
	if err != nil {
		t.Fatal(err)
	}
	name := f.Name()
	f.Close()
	if got := secretOpenFailure("probe", name); got == "" {
		t.Fatalf("readable file %s should be reported as opened", name)
	}
}
