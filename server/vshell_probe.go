package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// vshellTestReq is the body of POST /api/mcp/vshell/test — an unsaved connection
// probe from the MCP drawer's vshell panel. Credentials are sent only to the
// configured endpoint and never logged or echoed back.
type vshellTestReq struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// vshellProbeHTTPClient dials the vshell panel the same way the stdio adapter
// does (direct), but honours the maintenance proxy when one is configured so a
// "test connection" never bypasses the operator's egress policy. socks5 proxies
// are not supported here and surface as a direct-connection attempt.
func (s *Server) vshellProbeHTTPClient() *http.Client {
	const timeout = 20 * time.Second
	if s != nil && s.m != nil {
		if pu := s.maintenanceProxy(); pu != "" {
			if pu2, perr := url.Parse(pu); perr == nil && (pu2.Scheme == "http" || pu2.Scheme == "https") {
				return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyURL(pu2)}}
			}
		}
	}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil}}
}

// vshellBaseURL normalizes the user-entered panel address to a scheme-qualified
// root (no trailing slash).
func vshellBaseURL(raw string) (string, error) {
	b := strings.TrimSpace(raw)
	if b == "" {
		return "", fmt.Errorf("请填写 vshell 面板地址")
	}
	if !strings.Contains(b, "://") {
		b = "http://" + b
	}
	u, err := url.Parse(b)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("vshell 地址无效：%s", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("vshell 地址只支持 http/https")
	}
	u.Path = ""
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

// vshellDoJSON issues a request and decodes the {code,message,result} envelope.
func vshellDoJSON(ctx context.Context, client *http.Client, method, url string, headers map[string]string, body any) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text := strings.TrimSpace(string(raw))
		if len(text) > 300 {
			text = text[:300]
		}
		return nil, fmt.Errorf("HTTP %d：%s", resp.StatusCode, text)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("返回不是 JSON")
	}
	return data, nil
}

// testVshellConfig probes an unsaved vshell connection: login → dashboard/info.
// It returns the panel version and client counts on success so the operator can
// confirm they are talking to the right panel before saving.
func (s *Server) testVshellConfig(w http.ResponseWriter, r *http.Request) {
	var req vshellTestReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	base, err := vshellBaseURL(req.URL)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	client := s.vshellProbeHTTPClient()

	login, err := vshellDoJSON(ctx, client, http.MethodPost, base+"/api/login",
		map[string]string{"Content-Type": "application/json"},
		map[string]string{"username": req.Username, "password": req.Password})
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "登录失败：" + err.Error()})
		return
	}
	if code, _ := login["code"].(float64); code != 0 {
		msg, _ := login["message"].(string)
		writeJSON(w, 200, map[string]any{"ok": false, "error": "登录失败：" + msg})
		return
	}
	token := ""
	if res, ok := login["result"].(map[string]any); ok {
		token, _ = res["token"].(string)
	}
	if token == "" {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "登录成功但未返回 token"})
		return
	}

	hdr := map[string]string{
		"Authorization": "",
		"Token":         token,
		"Content-Type":  "application/json;charset=UTF-8",
	}
	info, err := vshellDoJSON(ctx, client, http.MethodGet, base+"/api/dashboard/info", hdr, nil)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": "面板信息获取失败：" + err.Error()})
		return
	}
	if code, _ := info["code"].(float64); code != 0 {
		msg, _ := info["message"].(string)
		writeJSON(w, 200, map[string]any{"ok": false, "error": "面板信息获取失败：" + msg})
		return
	}
	res, _ := info["result"].(map[string]any)
	out := map[string]any{"ok": true, "url": base}
	if v, ok := res["version"]; ok {
		out["version"] = v
	}
	if v, ok := res["clientOnlineCount"]; ok {
		out["client_online"] = v
	}
	if v, ok := res["clientCount"]; ok {
		out["client_total"] = v
	}
	writeJSON(w, 200, out)
}
