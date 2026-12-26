package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type schemaExecFunc func(context.Context, string, ...any) (sql.Result, error)

func (f schemaExecFunc) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return f(ctx, query, args...)
}

func TestApplySchemaRetriesOnlyDeadlocks(t *testing.T) {
	deadlockAttempts := 0
	delays := []time.Duration{}
	err := applySchemaWithRetry(t.Context(), schemaExecFunc(func(context.Context, string, ...any) (sql.Result, error) {
		deadlockAttempts++
		if deadlockAttempts < 3 {
			return nil, &pgconn.PgError{Code: "40P01", Message: "deadlock detected"}
		}
		return nil, nil
	}), func(delay time.Duration) {
		delays = append(delays, delay)
	})
	if err != nil {
		t.Fatal(err)
	}
	if deadlockAttempts != 3 {
		t.Fatalf("schema attempts=%d, want 3", deadlockAttempts)
	}
	if len(delays) != 2 || delays[0] != schemaDeadlockRetryDelays[0] || delays[1] != schemaDeadlockRetryDelays[1] {
		t.Fatalf("schema retry delays=%v", delays)
	}

	nonRetryable := errors.New("permission denied")
	nonRetryableAttempts := 0
	err = applySchemaWithRetry(t.Context(), schemaExecFunc(func(context.Context, string, ...any) (sql.Result, error) {
		nonRetryableAttempts++
		return nil, nonRetryable
	}), func(time.Duration) {
		t.Fatal("non-deadlock error must not be retried")
	})
	if !errors.Is(err, nonRetryable) || nonRetryableAttempts != 1 {
		t.Fatalf("non-retryable result: attempts=%d err=%v", nonRetryableAttempts, err)
	}
}

// testDSN returns the configured DSN, skipping the test when neither the env var
// nor a config file supplies one (DSN no longer has a built-in default).
func testDSN(t *testing.T) string {
	t.Helper()
	dsn, _, err := DSN()
	if err != nil {
		t.Skipf("no database config (%v) — skipping", err)
	}
	return dsn
}

// TestSeedRedirectorMCP verifies the redirector execution-hop MCP rows are seeded
// (both direct + reverse-relay), disabled by default, and idempotent. Skips if PG
// is unreachable. These rows are what the MCP page shows so the operator can fill
// url + Authorization and enable — without them the redirector is undiscoverable.
func TestSeedRedirectorMCP(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	defer d.Close()
	for _, name := range []string{"redirector", "redirector-relay"} {
		d.Exec(`DELETE FROM mcp_servers WHERE name=$1`, name)
		t.Cleanup(func() { d.Exec(`DELETE FROM mcp_servers WHERE name=$1`, name) })
	}
	if err := d.seedRedirectorMCP(); err != nil {
		t.Fatalf("seedRedirectorMCP: %v", err)
	}
	if err := d.seedRedirectorMCP(); err != nil { // idempotent on re-run
		t.Fatalf("seedRedirectorMCP (re-run): %v", err)
	}
	type row struct {
		transport, url string
		enabled        bool
	}
	got := map[string]row{}
	for _, name := range []string{"redirector", "redirector-relay"} {
		var r row
		if err := d.QueryRow(`SELECT transport, COALESCE(url,''), enabled FROM mcp_servers WHERE name=$1`, name).
			Scan(&r.transport, &r.url, &r.enabled); err != nil {
			t.Fatalf("seed 后找不到 %s: %v", name, err)
		}
		got[name] = r
	}
	if r := got["redirector"]; r.transport != "http" || r.enabled || r.url != "http://127.0.0.1:8790/mcp" {
		t.Errorf("redirector 行不对: %+v", r)
	}
	if r := got["redirector-relay"]; r.transport != "http" || r.enabled || r.url != "http://127.0.0.1:8791/mcp" {
		t.Errorf("redirector-relay 行不对: %+v", r)
	}
	var count int
	if err := d.QueryRow(`SELECT count(*) FROM mcp_servers WHERE name IN ('redirector','redirector-relay')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("重跑 seed 后应仍是 2 行，得到 %d（幂等失败）", count)
	}
}

// TestOpenSeed opens the live dev PG, applies schema, seeds, and verifies the
// builtin agents + their variable catalog exist. Skips if PG is unreachable.
func TestOpenSeed(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		t.Skipf("postgres unavailable (%v) — skipping", err)
	}
	defer d.Close()

	wantAgents := len(builtinAgents)
	var agents int
	if err := d.QueryRow(`SELECT count(*) FROM agents WHERE builtin`).Scan(&agents); err != nil {
		t.Fatal(err)
	}
	if agents != wantAgents {
		t.Fatalf("want %d builtin agents, got %d", wantAgents, agents)
	}

	// planner should have at least its seeded catalog vars
	wantPlannerVars := 0
	for _, a := range builtinAgents {
		if a.key == "planner" {
			wantPlannerVars = len(a.vars)
			break
		}
	}
	var plannerVars int
	if err := d.QueryRow(`
SELECT count(*) FROM agent_prompt_vars v
JOIN agents a ON a.id = v.agent_id
WHERE a.key = 'planner'`).Scan(&plannerVars); err != nil {
		t.Fatal(err)
	}
	if plannerVars < wantPlannerVars {
		t.Fatalf("want at least %d planner vars, got %d", wantPlannerVars, plannerVars)
	}

	// re-open must be idempotent (no duplicate agents)
	d2, err := Open(testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	if err := d2.QueryRow(`SELECT count(*) FROM agents WHERE builtin`).Scan(&agents); err != nil {
		t.Fatal(err)
	}
	if agents != wantAgents {
		t.Fatalf("after re-open want %d agents, got %d", wantAgents, agents)
	}
}
