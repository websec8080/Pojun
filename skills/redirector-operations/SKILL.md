---
name: redirector-operations
description: "Invoke this skill to run authorized operations through a redirector hop (a C2-style execution jump host in front of the target): direct MCP/HTTP agent or a reverse long-poll tunnel via relay, executing exec/http/tcp/dns on the redirector host, filtering output server-side to cut latency and tokens, and enforcing scope/audit."
tags:
  cwe: [CWE-284]
  attack: [T1090, T1572, T1105]
  class: [c2, redirector, tunneling, execution]
mcps: [redirector, redirector-relay]
---

# Redirector operations

Authorized targets only. The redirector executes commands and HTTP/TCP/DNS interactions on a separate host in front of the target, so target traffic and tooling run near the target while pojun stays on its own network. It is a C2 redirector for pojun tools, exposed as MCP tools.

## References

- `references/redirector-playbook.md` — deployment, direct vs reverse mode, scope/security, token-saving patterns and troubleshooting.
- `${SKILL_DIR}/references/redirector-playbook.md` — resolved absolute path inside the worker.
- `mcp-servers/redirector/README.md` (repo) — full config/API reference.

## Tools (MCP server `redirector` / `redirector-relay`)

- `redirector_status` — host, PID, configured scope and allowed commands.
- `redirector_exec` — run `command` or `argv` on the redirector; supports `timeout_s`, `max_bytes`, `include_regex`, `exclude_regex`, `head_lines`, `tail_lines`.
- `redirector_http` — send HTTP from the redirector; returns status, headers and filtered/truncated body.
- `redirector_tcp` — connect/banner/send to an in-scope host:port.
- `redirector_dns` — DNS lookups from the redirector.

## Operating rules

1. Confirm the redirector host, target scope (`scope_domains`/`scope_cidrs`), allowed commands and authorization before use. Keep `allow_private=false` unless the engagement explicitly covers private ranges.
2. Prefer structured tools (`redirector_http`, `redirector_tcp`, `redirector_dns`) over shell for scope enforcement; use `argv` instead of `command` where possible.
3. **Save tokens**: request filtered output (`include_regex`, `exclude_regex`, `head_lines`, `tail_lines`, `max_bytes`) and compact status/headers instead of dumping full scan/HTML output. Record evidence quotes and facts via pojun gates.
4. Keep the redirector token in environment/secret storage; use TLS/reverse proxy/VPN; never expose the agent/relay unauthenticated.
5. Every action is written to the redirector/relay audit JSONL — use it as the cleanup ledger and include it in reporting.
6. pojun target gate, scope and intercept approvals still apply to the agent's decisions; the redirector is an execution hop, not an authorization bypass.
7. On shutdown, stop the agent/relay, remove temporary files/payloads and review the audit log.
