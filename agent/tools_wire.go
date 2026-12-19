package agent

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	actool "github.com/Autumn-27/norma/tool"

	"github.com/chu0119/pojun/wire"
)

const (
	defaultWireTimeoutMS = 15000
	maxWireTimeoutMS     = 60000
)

// wireDirectAllowed 是服务端注入的「直连是否允许」闸门。nil = 直连禁用（默认，
// 也是安全默认：所有出站必须走记录代理）。
var wireDirectAllowed func() bool

// SetWireDirectAllowed 由 server 启动时注入一次：返回 true 时 raw_http/race_http
// 的 direct:true 才会真正绕过出口代理。传 nil 恢复默认禁用。
func SetWireDirectAllowed(f func() bool) { wireDirectAllowed = f }

// wireUseDirect 判定本次调用是否走直连。
func wireUseDirect(requested bool) bool {
	return requested && wireDirectAllowed != nil && wireDirectAllowed()
}

// wireDialer 构造 wire.DialContext。默认经 egressProxy 的 CONNECT 隧道拨出（与
// http_request 同源出口，流量进记录/管控）；direct=true 且服务端允许时直连 origin。
// egressProxy 为空时退化为直连（对齐 http_request 的 ProxyFromEnvironment 语义）。
func (t *ToolSet) wireDialer(direct bool) wire.DialContext {
	if direct || strings.TrimSpace(t.egressProxy) == "" {
		return (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	proxy := strings.TrimSpace(t.egressProxy)
	if !strings.Contains(proxy, "://") {
		proxy = "http://" + proxy
	}
	u, err := url.Parse(proxy)
	if err != nil || u.Host == "" {
		return (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	proxyHost := u.Host
	base := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := base.DialContext(ctx, network, proxyHost)
		if err != nil {
			return nil, fmt.Errorf("连接出口代理失败: %w", err)
		}
		if err := tunnelViaCONNECT(ctx, conn, addr, u); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return conn, nil
	}
}

// tunnelViaCONNECT 经 HTTP 代理对 addr 建立 CONNECT 隧道。oneByteReader 保证
// http.ReadResponse 不会把隧道里的目标字节也读进缓冲区（读越界会把目标响应吃掉）。
func tunnelViaCONNECT(ctx context.Context, conn net.Conn, addr string, proxy *url.URL) error {
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: addr},
		Host:   addr,
		Header: http.Header{},
	}
	if proxy.User != nil {
		if pass, ok := proxy.User.Password(); ok {
			req.Header.Set("Proxy-Authorization", "Basic "+
				base64.StdEncoding.EncodeToString([]byte(proxy.User.Username()+":"+pass)))
		}
	}
	if err := req.Write(conn); err != nil {
		return fmt.Errorf("出口代理 CONNECT 写入失败: %w", err)
	}
	br := bufio.NewReaderSize(oneByteReader{conn}, 1)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		return fmt.Errorf("出口代理 CONNECT 读取失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("出口代理 CONNECT 被拒: %s", resp.Status)
	}
	return nil
}

// oneByteReader 每次只吐 1 字节，让包在其上的 bufio.Reader 不会越过它已返回的
// 字节多读（保持隧道字节不被提前消费）。
type oneByteReader struct{ r io.Reader }

func (o oneByteReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return o.r.Read(p[:1])
}

// --- 工具入参（Body 用 string，避免 encoding/json 把 []byte 当 base64 解） ---

type wireToolHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type wireToolRequest struct {
	URL           string           `json:"url"`
	Method        string           `json:"method"`
	Headers       []wireToolHeader `json:"headers"`
	Body          string           `json:"body"`
	TLSServerName string           `json:"tls_server_name"`
	TimeoutMS     int              `json:"timeout_ms"`
}

func (r wireToolRequest) toWire() wire.RawHTTPRequest {
	out := wire.RawHTTPRequest{
		Method:        r.Method,
		URL:           r.URL,
		Body:          []byte(r.Body),
		TLSServerName: r.TLSServerName,
		TimeoutMS:     clampWireTimeout(r.TimeoutMS),
	}
	for _, h := range r.Headers {
		out.Headers = append(out.Headers, wire.Header{Name: h.Name, Value: h.Value})
	}
	return out
}

func clampWireTimeout(ms int) int {
	if ms <= 0 {
		return defaultWireTimeoutMS
	}
	if ms > maxWireTimeoutMS {
		return maxWireTimeoutMS
	}
	return ms
}

var wireHeaderSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"name":  map[string]any{"type": "string", "description": "header 名"},
		"value": map[string]any{"type": "string", "description": "header 值"},
	},
	"required": []string{"name", "value"},
}

var wireRequestSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"url":             map[string]any{"type": "string", "description": "绝对 URL（http/https）"},
		"method":          map[string]any{"type": "string", "description": "HTTP 方法，默认 GET"},
		"headers":         map[string]any{"type": "array", "items": wireHeaderSchema, "description": "请求头数组，保留顺序/大小写/重复"},
		"body":            map[string]any{"type": "string", "description": "请求体原文"},
		"tls_server_name": map[string]any{"type": "string", "description": "TLS SNI 覆盖（可选）"},
		"timeout_ms":      map[string]any{"type": "integer", "description": "超时毫秒，默认 15000，最大 60000"},
	},
	"required": []string{"url"},
}

// rawHTTPTool 暴露原始 HTTP/1.1 请求（保 header 顺序/大小写/重复），用于请求走私、
// 边界探测与无法用 net/http 表达的畸形请求。
func (t *ToolSet) rawHTTPTool() actool.CoreTool {
	return writeTool(
		"raw_http",
		"发一条**原始** HTTP/1.1 请求：header 的顺序、大小写、重复项原样保留，正文逐字节发送，"+
			"不做 net/http 的规范化（不自动补 Host/Content-Length，也不合并重复头）。适合请求走私、"+
			"畸形头、CL.TE/TE.CL 边界、Host 头覆盖、精确复现客户端字节等常规 http_request 表达不了的场景。\n"+
			"默认走与 http_request 相同的记录代理（流量照常进流量查看器）；direct:true 可绕过代理直连（需服务端开启）。\n"+
			"注意：这是**执行**工具，一次调用即完成一次请求并返回原始响应（status_line/headers/body/duration）。",
		obj(map[string]any{
			"url":             str("绝对 URL（http/https）"),
			"method":          str("HTTP 方法，默认 GET"),
			"headers":         map[string]any{"type": "array", "items": wireHeaderSchema, "description": "请求头数组 [{name,value}]，保留顺序/大小写/重复"},
			"body":            str("请求体原文（可选）"),
			"tls_server_name": str("TLS SNI 覆盖（可选）"),
			"timeout_ms":      intp("超时毫秒，默认 15000，最大 60000"),
			"direct":          map[string]any{"type": "boolean", "description": "是否绕过出口代理直连，默认 false（需服务端开启）"},
		}, "url"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				wireToolRequest
				Direct bool `json:"direct"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("参数解析失败: " + err.Error()), nil
			}
			if strings.TrimSpace(a.URL) == "" {
				return actool.Errorf("url 必填"), nil
			}
			t.noteTargetScope(a.URL)
			useDirect := wireUseDirect(a.Direct)
			res, err := wire.DoRawHTTP(ctx, a.toWire(), t.wireDialer(useDirect))
			if err != nil {
				return actool.Errorf(fmt.Sprintf("raw_http 失败：%v（若为连接错误，先确认目标可达或出口代理正常，不要直接判目标封板）", err)), nil
			}
			out := map[string]any{"result": res}
			if a.Direct && !useDirect {
				out["note"] = "direct 直连未启用（服务端开关关闭），本次已走出口代理"
			}
			return jsonResult(out)
		},
	)
}

// raceHTTPTool 暴露同步突发竞态（last_byte_h1 末字节释放 / h2_single_packet 单包），
// 用于请求竞态（race condition）探测。
func (t *ToolSet) raceHTTPTool() actool.CoreTool {
	return writeTool(
		"race_http",
		"同步发出 2~32 个请求做**竞态探测**：多个请求在同一屏障上同时放行，用于复现 TOCTOU/竞态窗口"+
			"（如并发兑换、并发改价、限量抢购）。两种模式：\n"+
			"- last_byte_h1：HTTP/1.1 末字节同步释放（各自连接最后 1 字节一起发出）；\n"+
			"- h2_single_packet：HTTP/2 单包，多流写进同一个 TCP 包发出。\n"+
			"用 requests 传 2~32 个不同请求，或用 single + count 发同一请求的 count 份副本。\n"+
			"默认走记录代理；direct:true 绕过（需服务端开启）。返回各状态码分布与每路响应摘要。",
		obj(map[string]any{
			"mode":     str("竞态模式：last_byte_h1 或 h2_single_packet"),
			"requests": map[string]any{"type": "array", "items": wireRequestSchema, "description": "2~32 个请求（与 single 二选一）"},
			"single":   wireRequestSchema,
			"count":    intp("single 的副本数（2~32）"),
			"direct":   map[string]any{"type": "boolean", "description": "是否绕过出口代理直连，默认 false（需服务端开启）"},
		}, "mode"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Mode     string            `json:"mode"`
				Requests []wireToolRequest `json:"requests"`
				Single   *wireToolRequest  `json:"single"`
				Count    int               `json:"count"`
				Direct   bool              `json:"direct"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("参数解析失败: " + err.Error()), nil
			}
			if a.Mode != wire.ModeLastByteH1 && a.Mode != wire.ModeH2SinglePacket {
				return actool.Errorf("mode 必须是 last_byte_h1 或 h2_single_packet"), nil
			}
			req := wire.RaceHTTPRequest{Mode: a.Mode, Count: a.Count}
			for _, r := range a.Requests {
				t.noteTargetScope(r.URL)
				req.Requests = append(req.Requests, r.toWire())
			}
			if a.Single != nil {
				t.noteTargetScope(a.Single.URL)
				cp := a.Single.toWire()
				req.Single = &cp
			}
			useDirect := wireUseDirect(a.Direct)
			res, err := wire.RaceHTTP(ctx, req, t.wireDialer(useDirect))
			if err != nil {
				return actool.Errorf("race_http 失败: " + err.Error()), nil
			}
			out := map[string]any{"result": res}
			if a.Direct && !useDirect {
				out["note"] = "direct 直连未启用（服务端开关关闭），本次已走出口代理"
			}
			return jsonResult(out)
		},
	)
}
