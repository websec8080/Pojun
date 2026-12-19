// Package wordlists 内置轻量字典：参数名 / API 路径段 / 子域名前缀 / 通用用户名。
//
// 纯数据，来自上游 ARTEX 精选词表（AGPL-3.0），go:embed 内嵌编译，作为内置
// 扫描器 / 模糊测试在没有外部 SecLists 时的兜底字典。每类一文件、每行一条，
// 无注释头，splitEntries 只做去空白 + 去空行 / # 行的防御性清洗。
package wordlists

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
)

//go:embed common.txt
var commonRaw string

//go:embed api.txt
var apiRaw string

//go:embed subdomains.txt
var subdomainsRaw string

//go:embed params.txt
var paramsRaw string

// Kind 标识一类内置字典。
type Kind string

const (
	Common     Kind = "common"     // 通用用户名 / 口令候选
	API        Kind = "api"        // API 路径段
	Subdomains Kind = "subdomains" // 常见子域名前缀
	Params     Kind = "params"     // 常见参数名
)

var all = map[Kind]string{
	Common:     commonRaw,
	API:        apiRaw,
	Subdomains: subdomainsRaw,
	Params:     paramsRaw,
}

// Lines 返回指定字典的条目（去空白、去空行 / # 行、按出现顺序去重）。
// 未知 kind 返回 nil。
func Lines(k Kind) []string {
	raw, ok := all[k]
	if !ok {
		return nil
	}
	return splitEntries(raw)
}

// Count 返回指定字典的条目数（未知 kind 返回 0）。
func Count(k Kind) int {
	return len(Lines(k))
}

// WriteTo 把四个内置字典原样落盘到 dir 下（common.txt / api.txt / subdomains.txt /
// params.txt），供 ffuf / gobuster 等扫描器在没有外部 SecLists 时直接 -w 使用。
// 目录不存在会自动创建；返回实际写入的文件绝对路径列表。写入失败返回已写入的部分与
// 错误——调用方自行决定是否因此阻断启动（默认 best-effort，不阻断）。
func WriteTo(dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var written []string
	for _, k := range []Kind{Common, API, Subdomains, Params} {
		raw, ok := all[k]
		if !ok {
			continue
		}
		name := string(k) + ".txt"
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
			return written, err
		}
		written = append(written, p)
	}
	return written, nil
}

func splitEntries(raw string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
