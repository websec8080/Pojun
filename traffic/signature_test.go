package traffic

import (
	"net/http"
	"testing"
)

func hdr(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

// 结构不变、值变化 → 同一 skeleton（签名对值不敏感）。
func TestSignatureStableAcrossValueChanges(t *testing.T) {
	a, fa := SignatureOf(200, hdr("Content-Type", "application/json"), []byte(`{"count":1,"user":{"name":"alice","token":"X"}}`))
	b, fb := SignatureOf(200, hdr("Content-Type", "application/json"), []byte(`{"count":2,"user":{"name":"bob","token":"Y"}}`))
	if a != b || fa != fb {
		t.Fatalf("同结构不同值应同签名：\n%q %q\n%q %q", a, fa, b, fb)
	}
}

// 结构不同 → 不同 skeleton。
func TestSignatureChangesOnStructure(t *testing.T) {
	a, _ := SignatureOf(200, hdr("Content-Type", "application/json"), []byte(`{"a":1}`))
	b, _ := SignatureOf(200, hdr("Content-Type", "application/json"), []byte(`{"a":1,"b":[1,2]}`))
	if a == b {
		t.Fatalf("不同结构不应同签名：%q", a)
	}
}

// header 名集合变化 → 不同 HeaderFP（大小写不敏感）。
func TestHeaderFPIgnoresCaseAndOrder(t *testing.T) {
	_, a := SignatureOf(200, hdr("Content-Type", "text/plain", "X-A", "1"), nil)
	_, b := SignatureOf(200, hdr("x-a", "1", "content-type", "text/plain"), nil)
	if a != b {
		t.Fatalf("header 名集合应大小写/顺序不敏感：%q vs %q", a, b)
	}
	_, c := SignatureOf(200, hdr("Content-Type", "text/plain", "Set-Cookie", "s"), nil)
	if a == c {
		t.Fatalf("新增 header 名应改变 HeaderFP：%q", a)
	}
}

// HTML：DOM 结构不变、文本变化 → 同 skeleton。
func TestHTMLSkeletonIgnoresText(t *testing.T) {
	a, _ := SignatureOf(200, hdr("Content-Type", "text/html"), []byte(`<html><body><h1>SECRET-ONE</h1></body></html>`))
	b, _ := SignatureOf(200, hdr("Content-Type", "text/html"), []byte(`<html><body><h1>SECRET-TWO</h1></body></html>`))
	if a != b {
		t.Fatalf("同 DOM 不同文本应同签名：%q vs %q", a, b)
	}
}

// 不透明文本：逐字节变化 → 不同签名（无结构可剥离，值敏感是唯一正确选择）。
func TestTextSkeletonIsValueSensitive(t *testing.T) {
	a, _ := SignatureOf(200, hdr("Content-Type", "text/plain"), []byte("hello"))
	b, _ := SignatureOf(200, hdr("Content-Type", "text/plain"), []byte("world"))
	if a == b {
		t.Fatalf("不同文本不应同签名：%q", a)
	}
	c, _ := SignatureOf(200, hdr("Content-Type", "text/plain"), []byte("hello"))
	if a != c {
		t.Fatalf("相同文本应同签名：%q vs %q", a, c)
	}
}
