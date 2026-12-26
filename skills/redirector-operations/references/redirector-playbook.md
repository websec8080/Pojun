# Redirector playbook

The redirector files ship in `mcp-servers/redirector/`. Copy that directory to the jump host (or run the relay next to pojun) — the host only needs Python 3.8+ (stdlib only, no pip dependencies).

## Direct mode (redirector reachable from pojun)

1. On the redirector host:
   ```bash
   cp mcp-servers/redirector/config.example.json redirector-config.json
   # edit scope_domains/scope_cidrs/allowed_commands; keep token in env
   export REDIRECTOR_TOKEN="$(openssl rand -hex 32)"
   python3 mcp-servers/redirector/agent.py --config redirector-config.json
   ```
2. Verify: `curl -H "Authorization: Bearer $REDIRECTOR_TOKEN" http://redirector:8790/status`.
3. In pojun: **MCP page → `redirector` (shipped, disabled)** — set URL `http://redirector:8790/mcp`, env `{"Authorization":"Bearer <token>"}` (masked/encrypted at rest), enable and bind to the agent. The seeded `redirector` row is a template.
4. Optional: HTTPS via `tls_cert`/`tls_key` or a TLS reverse proxy (then set `insecure` only for self-signed).

## Reverse mode (redirector has no inbound port)

1. Next to pojun, run relay:
   ```bash
   export REDIRECTOR_TOKEN="$(openssl rand -hex 32)"        # pojun → relay
   export REDIRECTOR_AGENT_TOKEN="$(openssl rand -hex 32)"  # redirector → relay
   python3 mcp-servers/redirector/relay.py --config mcp-servers/redirector/relay-config.example.json
   ```
2. On redirector:
   ```bash
   export REDIRECTOR_AGENT_TOKEN="..."
   python3 mcp-servers/redirector/agent.py --config reverse-config.json   # mode=reverse, relay_url=...
   ```
3. In pojun: MCP page `redirector-relay` (shipped, disabled) — URL `http://relay:8791/mcp`, headers `Authorization: Bearer <api-token>` and `X-Redirector-Target: redirector-1`.
4. Confirm registration: `curl -H "Authorization: Bearer $REDIRECTOR_TOKEN" http://relay:8791/status` lists the agent.

## Token-saving patterns

- Web: `redirector_http` with `include_headers=true`, `max_bytes=16384`, `include_regex` for interesting fields; avoid full HTML dumps.
- Ports: `redirector_tcp` per port or `redirector_exec` nmap `-oG -` with `include_regex`.
- Content: `redirector_exec` ffuf `-s` + `head_lines`/`exclude_regex`; nuclei `-jsonl` + `include_regex`.
- Evidence: keep a compact JSON result in the task, then quote exact evidence in findings via pojun gates (`record_fact` / `report_finding`).

## Troubleshooting

- `401 unauthorized`: token mismatch between agent/relay/pojun header.
- `503 no redirector agent registered`: reverse agent is not polling the relay (network/TLS/token) or wrong `agent_name`.
- `504 timed out`: agent unreachable or command exceeded `timeout_s + 15s`; check relay `/status`.
- `403 outside scope`: add the exact domain/CIDR to redirector config (with authorization) or use an in-scope target.
- `command not found`: install the tool on the redirector host or add it to the image.
