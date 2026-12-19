// Package wordlists 内置轻量字典：参数名 / API 路径段 / 子域名前缀 / 通用用户名。
//
// 纯数据，来自上游 ARTEX 精选词表（AGPL-3.0），go:embed 内嵌编译，作为内置
// 扫描器 / 模糊测试在没有外部 SecLists 时的兜底字典。每类一文件、每行一条，
// 无注释头，splitEntries 只做去空白 + 去空行 / # 行的防御性清洗。
package wordlists

import (
	_ "embed"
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
