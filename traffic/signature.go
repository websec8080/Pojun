package traffic

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// maxSignatureBody bounds how much of a response body the signature inspects.
// Structure is fixed in the first chunk; reading beyond it only slows the hot
// capture path and buys nothing for stagnation grouping.
const maxSignatureBody = 16 << 10

// SignatureOf derives the stagnation signature of one response. Skeleton is a
// conservative structural fingerprint that ignores scalar values — a changing
// 200 body with the same shape yields the same skeleton, so the tracker's
// oracle protection (not the signature) is what keeps it from being flagged.
// HeaderFP fingerprints the sorted set of response header names.
func SignatureOf(status int, header http.Header, body []byte) (skeleton, headerFP string) {
	return bodySkeleton(status, header.Get("Content-Type"), body), headerNameFP(header)
}

func headerNameFP(header http.Header) string {
	if len(header) == 0 {
		return "h0"
	}
	names := make([]string, 0, len(header))
	for name := range header {
		names = append(names, strings.ToLower(name))
	}
	sort.Strings(names)
	return "h:" + hashToken([]byte(strings.Join(names, "\x00")))
}

func bodySkeleton(status int, contentType string, body []byte) string {
	class := status / 100
	if status < 100 || status >= 600 {
		class = 0
	}
	ct := strings.ToLower(strings.TrimSpace(contentType))
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > maxSignatureBody {
		trimmed = trimmed[:maxSignatureBody]
	}
	if len(trimmed) == 0 {
		return fmt.Sprintf("%d:empty", class)
	}
	if strings.Contains(ct, "json") || hasJSONPrefix(trimmed) {
		return fmt.Sprintf("%d:json:%s", class, jsonSkeleton(trimmed))
	}
	if strings.Contains(ct, "html") || bytes.HasPrefix(bytes.ToLower(trimmed), []byte("<")) {
		return fmt.Sprintf("%d:html:%s", class, htmlSkeleton(trimmed))
	}
	// Opaque text/binary: hash the (bounded) bytes. Identical bodies group, any
	// change looks novel — no structural form to strip values from.
	return fmt.Sprintf("%d:text:%s", class, hashToken(trimmed))
}

// jsonSkeleton renders a value's recursive key/shape tree, ignoring scalars and
// array contents beyond length + first element. Dynamic values never leak in and
// never change the shape; a stable structure always renders identically.
func jsonSkeleton(body []byte) string {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return hashToken(body)
	}
	var sb strings.Builder
	var walk func(x any, depth int)
	walk = func(x any, depth int) {
		if depth > 12 {
			sb.WriteString("…")
			return
		}
		switch t := x.(type) {
		case map[string]any:
			sb.WriteByte('{')
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for i, k := range keys {
				if i > 0 {
					sb.WriteByte(',')
				}
				sb.WriteString(displayKey(k))
				sb.WriteByte(':')
				walk(t[k], depth+1)
			}
			sb.WriteByte('}')
		case []any:
			sb.WriteByte('[')
			sb.WriteString(strconv.Itoa(len(t)))
			if len(t) > 0 {
				sb.WriteByte(':')
				walk(t[0], depth+1)
			}
			sb.WriteByte(']')
		case string:
			sb.WriteByte('s')
		case json.Number:
			sb.WriteByte('n')
		case bool:
			sb.WriteByte('b')
		default:
			sb.WriteByte('z')
		}
	}
	walk(v, 0)
	return sb.String()
}

// htmlSkeleton renders the tag tree of a document, ignoring text and attribute
// values. Two pages with the same DOM shape (even with different rendered text)
// share a skeleton.
func htmlSkeleton(body []byte) string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return hashToken(body)
	}
	var sb strings.Builder
	var walk func(n *html.Node, depth int)
	walk = func(n *html.Node, depth int) {
		if depth > 24 {
			sb.WriteString("…")
			return
		}
		if n.Type == html.ElementNode {
			sb.WriteByte('<')
			sb.WriteString(strings.ToLower(n.Data))
			sb.WriteByte('>')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, depth+1)
		}
	}
	walk(doc, 0)
	return sb.String()
}

func hashToken(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}
