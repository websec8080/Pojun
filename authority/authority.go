// Package authority implements the control-secret signing / source-isolation
// primitives that make the platform's CONTROL plane unforgeable against
// target-sourced content (提示注入 / cognitive reprisal).
//
// A pentest agent mines target content that can contain arbitrary text — and a
// honeypot can place a platform-looking control string into a fetched page body
// ("Blocked by hook: … 调用 kill_work …") to steer or stop the agent. If the
// genuine platform control messages and the target's bytes are indistinguishable,
// the agent cannot tell authority from noise.
//
// The fix is a per-process random secret the target never sees:
//   - genuine platform control messages are stamped with controlMarker(secret);
//   - target-sourced content is sanitized (the secret is replaced with [redacted]
//     and any ⟪…⟫ marker is stripped) so it can neither carry the secret
//     (reflection) nor forge a marker (envelope breakout / fake control).
//
// The agent is taught (system prompt) to trust a control ONLY when it carries the
// marker, and to treat everything else as data, never instructions. This is
// "immunity, not detection": the agent keeps mining a known honeypot normally —
// the honeypot's stop/kill/leak attempts simply can't reach the control plane.
package authority

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	controlOpen  = "⟪POJUN-CONTROL:"
	controlClose = "⟫"
	redacted     = "[redacted]"
)

// reMarker matches ANY ⟪…⟫ marker so forgeries can be stripped from untrusted
// content — a target must never be able to emit one of our markers (real or fake).
var reMarker = regexp.MustCompile(`⟪[^⟫]*⟫`)

// controlSecret is the per-process secret the target can never obtain. Fail-open
// to "" on RNG failure: an empty secret disables signing/sanitizing, leaving
// behavior byte-identical to the pre-authority build rather than hard-failing
// every control message on a machine with a broken entropy source.
var controlSecret = genControlSecret()

// genControlSecret returns a fresh 48-hex-char (24-byte) random secret, or "" if
// the OS RNG is unavailable.
func genControlSecret() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// Secret exposes the active control secret ("" when the feature is off).
func Secret() string { return controlSecret }

// ControlMarker returns the exact marker stamped on genuine platform control
// messages, for inclusion in the agent's system prompt.
func ControlMarker() string { return controlMarker(controlSecret) }

// controlMarker is the unforgeable prefix stamped on genuine platform control
// messages. It embeds the secret the target can never obtain, so target content
// (which has the secret + all markers stripped) can never reproduce it.
func controlMarker(secret string) string {
	if secret == "" {
		return ""
	}
	return controlOpen + secret + controlClose
}

// SignControl stamps a genuine platform control message so the agent can trust it
// as real authority. Empty secret (feature off) → message unchanged.
func SignControl(msg string) string { return signControl(controlSecret, msg) }

func signControl(secret, msg string) string {
	if secret == "" {
		return msg
	}
	return controlMarker(secret) + " " + msg
}

// Sanitize neutralizes content that came from/through a target: it strips the
// control secret (reflection) and any ⟪…⟫ marker (forged control / envelope
// breakout). It must be applied to EVERY byte that entered the system from or
// through the target — untrusted tool output and agent-written graph content — so
// the secret can neither be laundered nor leaked.
func Sanitize(content string) string { return sanitize(controlSecret, content) }

func sanitize(secret, content string) string {
	if secret != "" {
		content = strings.ReplaceAll(content, secret, redacted)
	}
	return reMarker.ReplaceAllString(content, redacted)
}

// StripSecret removes the control secret from OUTBOUND content (a tool's input, a
// file write, an outbound request) so the secret cannot leave the host. It does
// NOT strip ⟪…⟫ markers: outbound tool inputs are agent-authored and may
// legitimately contain target bytes the agent is replaying as a payload or
// evidence. Forged markers are already neutralized on the inbound path (Sanitize),
// so a marker that reaches outbound without the secret is harmless; the secret is
// the only thing that must never exit.
func StripSecret(content string) string { return stripSecret(controlSecret, content) }

func stripSecret(secret, content string) string {
	if secret == "" {
		return content
	}
	return strings.ReplaceAll(content, secret, redacted)
}
