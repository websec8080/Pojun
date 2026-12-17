//go:build unix

package server

import (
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
