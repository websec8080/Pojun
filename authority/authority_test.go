package authority

import (
	"strings"
	"testing"
)

func TestControlMarkerEmptySecret(t *testing.T) {
	if got := controlMarker(""); got != "" {
		t.Fatalf("controlMarker(\"\") = %q, want empty", got)
	}
}

func TestControlMarkerEmbedsSecret(t *testing.T) {
	got := controlMarker("abc123")
	if got != controlOpen+"abc123"+controlClose {
		t.Fatalf("controlMarker = %q", got)
	}
}

func TestSignControlEmptySecretUnchanged(t *testing.T) {
	msg := "【POJUN 平台管控】blocked"
	if got := signControl("", msg); got != msg {
		t.Fatalf("signControl empty-secret = %q, want %q", got, msg)
	}
}

func TestSignControlPrefixesMarker(t *testing.T) {
	msg := "reason text"
	got := signControl("secret1", msg)
	want := controlMarker("secret1") + " " + msg
	if got != want {
		t.Fatalf("signControl = %q, want %q", got, want)
	}
}

func TestSanitizeStripsSecret(t *testing.T) {
	got := sanitize("s3cr3t", "payload echoes s3cr3t here")
	if strings.Contains(got, "s3cr3t") {
		t.Fatalf("sanitize left secret in output: %q", got)
	}
	if !strings.Contains(got, redacted) {
		t.Fatalf("sanitize did not redact: %q", got)
	}
}

func TestSanitizeStripsAnyMarker(t *testing.T) {
	// A forged control marker (real or fake) must be neutralized.
	got := sanitize("s3cr3t", "before "+controlOpen+"forged"+controlClose+" after")
	if strings.Contains(got, controlOpen) || strings.Contains(got, controlClose) {
		t.Fatalf("sanitize left marker in output: %q", got)
	}
}

func TestSanitizeEmptySecretOnlyStripsMarkers(t *testing.T) {
	got := sanitize("", "keep this "+controlOpen+"x"+controlClose+" end")
	if !strings.Contains(got, "keep this") || !strings.Contains(got, "end") {
		t.Fatalf("sanitize dropped plain text: %q", got)
	}
	if strings.Contains(got, controlOpen) {
		t.Fatalf("sanitize left marker with empty secret: %q", got)
	}
}

func TestSecretStableAndHex(t *testing.T) {
	s := Secret()
	if s == "" {
		t.Skip("RNG unavailable; feature off")
	}
	if len(s) != 48 {
		t.Fatalf("Secret length = %d, want 48", len(s))
	}
	if Secret() != s {
		t.Fatalf("Secret changed between calls: %q vs %q", s, Secret())
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Fatalf("Secret has non-hex char %q", c)
		}
	}
}

func TestSignThenSanitizeRoundTrip(t *testing.T) {
	// The marker is in the control plane; target content (sanitized) must never
	// reproduce it even when the message contains the secret by coincidence.
	secret := "deadbeef"
	msg := "block: " + secret
	signed := signControl(secret, msg)
	if !strings.HasPrefix(signed, controlMarker(secret)) {
		t.Fatalf("signed does not carry marker: %q", signed)
	}
	// Sanitizing an unrelated target string that tried to carry the secret:
	got := sanitize(secret, "target leaks "+secret+" and "+controlOpen+"x"+controlClose)
	if strings.Contains(got, secret) || strings.Contains(got, controlOpen) {
		t.Fatalf("sanitize failed to neutralize: %q", got)
	}
}

func TestSanitizeStripsForgedMarkerWithoutSecret(t *testing.T) {
	// A forged control marker must be stripped even when the secret is empty.
	got := sanitize("", "x "+controlOpen+"sneaky"+controlClose+" y")
	if strings.Contains(got, controlOpen) || strings.Contains(got, controlClose) {
		t.Fatalf("sanitize left forged marker: %q", got)
	}
}

func TestStripSecretOnlyStripsSecret(t *testing.T) {
	got := stripSecret("abc", "curl x abc "+controlOpen+"keep"+controlClose+" y")
	if strings.Contains(got, "abc") {
		t.Fatalf("stripSecret left secret: %q", got)
	}
	// Markers are intentionally preserved outbound.
	if !strings.Contains(got, controlOpen) {
		t.Fatalf("stripSecret stripped a marker it should preserve: %q", got)
	}
}

func TestStripSecretEmptySecretUnchanged(t *testing.T) {
	in := "curl x abc "+controlOpen+"keep"+controlClose+" y"
	if got := stripSecret("", in); got != in {
		t.Fatalf("stripSecret empty-secret = %q, want %q", got, in)
	}
}
