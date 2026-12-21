package db

import (
	"regexp"
	"testing"
)

// 内置规则表与真实分流行为的一致性。
//
// 上一份测试（intercept_builtin_rules_test.go）断言的是「分类字段对不对」，
// 这一份断言的是「按分类分组后，每条规则实际会走到哪条路径」——把分类从
// 声明变成可验证的行为。
//
// 判别方式：明令禁止类命中 → 不需要模型就能判定（action=deny 直接拦）；
// 研判类命中 → action=judge，交给模型。

// 明令禁止类规则命中时，规则本身的 action 必须是 deny——模型在这条路径上
// 永远不会被调用。
func TestHardDenyRulesResolveWithoutModel(t *testing.T) {
	for _, r := range builtinInterceptRules {
		if r.class != classHardDeny {
			continue
		}
		if r.action != "deny" {
			t.Errorf("明令禁止类规则 %q 的 action=%q，模型路径不会被走到（应为 deny）", r.name, r.action)
		}
	}
}

// 研判类规则命中时，规则本身的 action 必须是 judge——模型会被调用。
func TestJudgeRulesRouteToModel(t *testing.T) {
	for _, r := range builtinInterceptRules {
		if r.class != classJudge {
			continue
		}
		if r.action != "judge" {
			t.Errorf("研判类规则 %q 的 action=%q，不会走到模型（应为 judge）", r.name, r.action)
		}
	}
}

// 能力边界变更类规则命中时走 allow——记录后自动放行，既不是模型裁决也不是
// 人工审批（也不再是直接拒绝）。
func TestAuditRulesAutoAllow(t *testing.T) {
	for _, r := range builtinInterceptRules {
		if r.class != classAudit {
			continue
		}
		if r.action != "allow" {
			t.Errorf("记录后自动放行类规则 %q 的 action=%q（应为 allow）", r.name, r.action)
		}
	}
}

// 人工确认类规则命中时走 ask——同步阻塞等操作员在审批页决定，超时/拒绝即拦截。
func TestAskRulesRequireHumanApproval(t *testing.T) {
	for _, r := range builtinInterceptRules {
		if r.class != classAsk {
			continue
		}
		if r.action != "ask" {
			t.Errorf("人工确认类规则 %q 的 action=%q（应为 ask）", r.name, r.action)
		}
		if r.timeoutAction != "deny" {
			t.Errorf("人工确认类规则 %q 的 timeout_action=%q（外部执行面超时应拒绝，不能放行）", r.name, r.timeoutAction)
		}
	}
}

// 关键行为断言：同一条命令，命中「明令禁止」类规则时被拒；命中「研判」类
// 规则时走模型——这正是用户要的「哪些明令禁止、哪些交给 Agent 研判」。
func TestSameCommandDifferentRulesDifferentPaths(t *testing.T) {
	byName := builtinRulesByName()

	// rm -rf 同时出现在两条规则里：一条硬禁（清空系统关键目录）、一条研判
	// （递归强制删除 rm -rf）。按 priority DESC、id ASC 的匹配顺序，先命中的
	// 决定走向——这里验证两条规则的分类确实不同，也就是**走向不同**。
	hard := byName["[内置] 清空系统关键目录"]
	judge := byName["[内置] 递归强制删除 rm -rf"]
	if hard.class != classHardDeny || judge.class != classJudge {
		t.Fatalf("两条 rm 规则的分类不对：清空=%s 递归=%s", hard.class, judge.class)
	}
	if hard.action != "deny" || judge.action != "judge" {
		t.Fatalf("两条 rm 规则的动作不对：清空=%q 递归=%q", hard.action, judge.action)
	}

	// 两条规则都能匹配 rm -rf /etc/* —— 走向由 priority 决定。
	re := regexp.MustCompile(hard.pattern)
	if !re.MatchString(`rm -rf /etc/*`) {
		t.Error("硬禁规则应匹配 rm -rf /etc/*")
	}
	re2 := regexp.MustCompile(judge.pattern)
	if !re2.MatchString(`rm -rf /etc/*`) {
		t.Error("研判规则应匹配 rm -rf /etc/*")
	}
	// 硬禁那条 priority 更高（100），所以在真实库里先命中 → 直接拒绝。
	if hard.priority < judge.priority {
		t.Errorf("硬禁规则的 priority(%d)必须不低于研判规则(%d)，否则走向不确定",
			hard.priority, judge.priority)
	}
}

// vshell 规则只拦「能力变更」工具（命令执行/隧道/文件/插件），只读查询工具
// （list/read/get 类）不进拦截、不走审批。锁住这份名单，避免后续误把只读工具
// 拖进人工审批（阻塞 worker）或漏掉执行面工具（失去把关）。
func TestVshellRuleGatesCapabilityChangeToolsOnly(t *testing.T) {
	byName := builtinRulesByName()
	rule, ok := byName["[内置] vshell 外部 C2 能力变更"]
	if !ok {
		t.Fatal("内置规则「[内置] vshell 外部 C2 能力变更」不存在")
	}
	if rule.class != classAsk || rule.action != "ask" {
		t.Fatalf("vshell 规则 class=%s action=%s，应为 ask", rule.class, rule.action)
	}
	re := regexp.MustCompile(rule.pattern)
	gated := []string{
		"mcp__vshell__exec_cmd", "mcp__vshell__exec_async",
		"mcp__vshell__write_file", "mcp__vshell__remove_file",
		"mcp__vshell__upload_file", "mcp__vshell__download_from_agent",
		"mcp__vshell__deploy_tool",
		"mcp__vshell__start_socks5", "mcp__vshell__stop_socks5",
		"mcp__vshell__tunnel_curl",
		"mcp__vshell__send_http", "mcp__vshell__compare_http",
	}
	for _, name := range gated {
		if !re.MatchString(name) {
			t.Errorf("vshell 能力变更工具 %q 应命中审批规则，实际未命中", name)
		}
	}
	readonly := []string{
		"mcp__vshell__server_info", "mcp__vshell__list_clients",
		"mcp__vshell__get_disks", "mcp__vshell__list_dir",
		"mcp__vshell__read_file", "mcp__vshell__list_tunnels",
		"mcp__vshell__list_listeners", "mcp__vshell__list_runners",
		"mcp__vshell__diagnose",
	}
	for _, name := range readonly {
		if re.MatchString(name) {
			t.Errorf("vshell 只读查询工具 %q 不应命中审批规则", name)
		}
	}
}

// 内置规则表必须覆盖三条路径上的全部类别，且每类都非空——
// 缺一类就说明「明令禁止 vs 交 Agent 研判 vs 记录后自动放行」有一边是空的。
// （v0.3.87 起回连接收器有了真实实现，audit 类恢复有内置规则。）
func TestBuiltinRuleClassesAreAllPopulated(t *testing.T) {
	counts := map[string]int{}
	for _, r := range builtinInterceptRules {
		counts[r.class]++
	}
	for _, class := range []string{classHardDeny, classJudge, classAudit, classAsk} {
		if counts[class] == 0 {
			t.Errorf("分类 %q 没有任何内置规则——「明令禁止/交 Agent 研判/记录后自动放行/人工确认」有一边是空的", class)
		}
	}
}
