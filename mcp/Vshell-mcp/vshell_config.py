#!/usr/bin/env python3
"""Vshell MCP 一键认证配置工具

用法:
  python vshell_config.py                          # 交互式安装
  python vshell_config.py --url http://<IP>:<PORT> --write-mcp   # 一键写入 mcp.json
  python vshell_config.py --fix-mcpjson                        # 修复 enabledMcpjsonServers（v3.2）
  python vshell_config.py --uninstall               # 卸载（仅删配置，保留文件）
  python vshell_config.py --reinstall              # 一键重装

交互模式直接回车即可，非交互模式传参。
"""

import argparse
import base64
import io
import json
import os
import sys
from pathlib import Path

try:
    import httpx
except ImportError:
    print("[-] 需要 httpx 库: pip install httpx")
    sys.exit(1)


# 修复 Windows GBK 终端下的 UTF-8 输出
if hasattr(sys.stdout, 'reconfigure'):
    sys.stdout.reconfigure(encoding='utf-8')
elif hasattr(sys.stdout, 'buffer'):
    sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding='utf-8')


def banner():
    print("""
╔══════════════════════════════════════╗
║      Vshell MCP 一键认证配置工具      ║
║      登录 → 取Token → 生成配置       ║
╚══════════════════════════════════════╝
""")


def get_input(prompt, default=None):
    """交互式输入，支持默认值"""
    if default:
        val = input(f"  {prompt} [{default}]: ").strip()
        return val if val else default
    return input(f"  {prompt}: ").strip()


def login(vshell_url, username, password):
    """登录 Vshell 获取 JWT Token"""
    login_url = f"{vshell_url.rstrip('/')}/api/login"

    # Step 1: 登录获取 Token
    print(f"\n  → 正在登录 {login_url} ...")
    try:
        r = httpx.post(
            login_url,
            json={"username": username, "password": password},
            timeout=10,
        )
        data = r.json()
    except httpx.ConnectError:
        print(f"  ✗ 无法连接: {vshell_url}")
        return None, None
    except httpx.TimeoutException:
        print(f"  ✗ 连接超时: {vshell_url}")
        return None, None
    except json.JSONDecodeError:
        print(f"  ✗ 响应不是 JSON: {r.text[:200]}")
        return None, None
    except Exception as e:
        print(f"  ✗ 请求失败: {e}")
        return None, None

    # 解析登录结果
    token = None
    code = data.get("code")

    if code == 0:
        # 标准格式: {"code":0,"result":{"token":"eyJ..."}}
        token = data.get("result", {}).get("token")
    elif data.get("success"):
        # 备用格式: {"success":true,"result":"eyJ..."}
        token = data.get("result")
    elif data.get("token"):
        # 备用格式: {"token":"eyJ..."}
        token = data.get("token")
    elif data.get("accessToken"):
        # 备用格式: {"accessToken":"eyJ..."}
        token = data.get("accessToken")

    if not token:
        print(f"  ✗ 登录失败，响应: {json.dumps(data, ensure_ascii=False)[:300]}")
        return None, None

    if not token.startswith("ey"):
        print(f"  ⚠ Token 格式异常（不是 JWT），但仍继续: {token[:40]}...")

    # Step 2: 用 Token 验证一下
    basic = "Basic " + base64.b64encode(f"{username}:{password}".encode()).decode()
    verify_url = f"{vshell_url.rstrip('/')}/api/dashboard/info"
    try:
        r2 = httpx.get(verify_url, headers={
            "Authorization": basic,
            "Token": token,
        }, timeout=5)
        vdata = r2.json()
        if vdata.get("code") == 0:
            result = vdata.get("result", {})
            print(f"  ✓ 验证通过")
            print(f"    版本: {result.get('version', '?')}")
            print(f"    Agent: {result.get('clientOnlineCount', 0)} 在线 / {result.get('clientCount', 0)} 总数")
            print(f"    授权截止: {result.get('licTime', '?')}")
        else:
            print(f"  ⚠ 验证响应异常: {vdata.get('message', str(vdata))[:100]}")
    except Exception as e:
        print(f"  ⚠ 验证请求失败（Token 可能无效）: {e}")

    return token, basic


def generate_config(vshell_url, token, basic, output_path=None):
    """生成 .claude/settings.json 配置段"""
    url = vshell_url.rstrip("/")

    # 自动获取 server.py 路径（与本脚本同目录）
    _script_dir = Path(__file__).resolve().parent
    _server_path = str(_script_dir / "server.py")

    config = {
        "VSHELL_URL": url,
        "VSHELL_TOKEN": token,
        "VSHELL_BASICAUTH": basic,
    }

    settings_block = f'''{{
  "mcpServers": {{
    "vshell": {{
      "command": "python",
      "args": ["{_server_path}"],
      "env": {{
        "VSHELL_URL": "{url}",
        "VSHELL_TOKEN": "{token}",
        "VSHELL_BASICAUTH": "{basic}"
      }}
    }}
  }}
}}'''

    print(f"\n  ──────────────────────────────────────────")
    print(f"  📋 生成的 MCP 配置（复制到 .claude/settings.json）")
    print(f"  ──────────────────────────────────────────")
    print()
    print(settings_block)
    print()

    # 写入文件
    if output_path:
        try:
            output_path = Path(output_path)
            output_path.parent.mkdir(parents=True, exist_ok=True)
            # 读取现有配置或新建
            existing = {}
            if output_path.exists():
                existing = json.loads(output_path.read_text(encoding="utf-8"))
            mcp = existing.get("mcpServers", {})
            mcp["vshell"] = {
                "command": "python",
                "args": [_server_path],
                "env": dict(config),
            }
            existing["mcpServers"] = mcp
            output_path.write_text(
                json.dumps(existing, indent=2, ensure_ascii=False) + "\n",
                encoding="utf-8",
            )
            print(f"  ✓ 已写入: {output_path.resolve()}")
        except Exception as e:
            print(f"  ✗ 写入失败: {e}")

    # 同时生成环境变量模板
    print(f"  ──────────────────────────────────────────")
    print(f"  📋 环境变量（直接导出或配置 .env）")
    print(f"  ──────────────────────────────────────────")
    print()
    for k, v in config.items():
        print(f"  set {k}={v}")
    print()

    return settings_block


def test_connection(vshell_url, token, basic):
    """测试连接并显示关键功能是否可用"""
    url = vshell_url.rstrip("/")
    headers = {
        "Authorization": basic,
        "Token": token,
        "Content-Type": "application/json;charset=UTF-8",
    }

    results = []

    # 1. Dashboard
    try:
        r = httpx.get(f"{url}/api/dashboard/info", headers=headers, timeout=5)
        d = r.json()
        if d.get("code") == 0:
            results.append(("Dashboard", "✓"))
        else:
            results.append(("Dashboard", f"✗ {d.get('message','')}"))
    except Exception as e:
        results.append(("Dashboard", f"✗ {e}"))

    # 2. Agent 列表
    try:
        r = httpx.post(
            f"{url}/api/client/list",
            headers=headers,
            json={"page": 1, "pageSize": 5, "status": True},
            timeout=5,
        )
        d = r.json()
        if d.get("code") == 0:
            total = d.get("result", {}).get("total", 0)
            online = d.get("result", {}).get("clientOnlineCount", 0)
            results.append(("Agent 列表", f"✓ {total} 台, {online} 在线"))
        else:
            results.append(("Agent 列表", f"✗ {d.get('message','')}"))
    except Exception as e:
        results.append(("Agent 列表", f"✗ {e}"))

    # 3. 隧道
    try:
        r = httpx.post(
            f"{url}/api/tunnel/list",
            headers=headers,
            json={"page": 1, "pageSize": 5, "ClientId": 0},
            timeout=5,
        )
        if r.status_code == 200:
            results.append(("SOCKS5 隧道", "✓ API 可用"))
        else:
            results.append(("SOCKS5 隧道", f"✗ HTTP {r.status_code}"))
    except Exception as e:
        results.append(("SOCKS5 隧道", f"✗ {e}"))

    # 4. Runner
    try:
        r = httpx.get(f"{url}/api/runner/list", headers=headers, timeout=5)
        if r.status_code == 200:
            results.append(("内置工具", "✓ API 可用"))
        else:
            results.append(("内置工具", f"✗ HTTP {r.status_code}"))
    except Exception as e:
        results.append(("内置工具", f"✗ {e}"))

    print(f"  ──────────────────────────────────────────")
    print(f"  🔍 功能测试")
    print(f"  ──────────────────────────────────────────")
    for name, status in results:
        print(f"    {name:20s}  {status}")
    print()


def unregister_from_claude_json():
    """从 ~/.claude.json 的 projects 中移除 vshell MCP 配置

    v3.2 修复：同时清理 enabledMcpjsonServers / disabledMcpjsonServers
    """
    claude_json = Path.home() / ".claude.json"
    if not claude_json.exists():
        print(f"  ✗ 未找到 {claude_json}")
        return False

    try:
        data = json.loads(claude_json.read_text(encoding="utf-8"))
    except Exception as e:
        print(f"  ✗ 读取 {claude_json} 失败: {e}")
        return False

    projects = data.get("projects", {})
    found = False

    for proj_key, proj_val in projects.items():
        if not isinstance(proj_val, dict):
            continue
        mcp = proj_val.get("mcpServers", {})
        if "vshell" in mcp:
            del mcp["vshell"]
            proj_val["mcpServers"] = mcp
            found = True
            print(f"  ✓ 已从 projects['{proj_key}'].mcpServers 移除 vshell")

        # 检查 disabledMcpServers
        disabled = proj_val.get("disabledMcpServers", [])
        if "vshell" in disabled:
            disabled.remove("vshell")
            proj_val["disabledMcpServers"] = disabled
            found = True
            print(f"  ✓ 已从 projects['{proj_key}'].disabledMcpServers 移除 vshell")

        # ★ 新增：清理 enabledMcpjsonServers（v3.2）
        enabled_mcpjson = proj_val.get("enabledMcpjsonServers", [])
        if "vshell" in enabled_mcpjson:
            enabled_mcpjson.remove("vshell")
            proj_val["enabledMcpjsonServers"] = enabled_mcpjson
            found = True
            print(f"  ✓ 已从 projects['{proj_key}'].enabledMcpjsonServers 移除 vshell")

        # ★ 新增：清理 disabledMcpjsonServers（v3.2）
        disabled_mcpjson = proj_val.get("disabledMcpjsonServers", [])
        if "vshell" in disabled_mcpjson:
            disabled_mcpjson.remove("vshell")
            proj_val["disabledMcpjsonServers"] = disabled_mcpjson
            found = True
            print(f"  ✓ 已从 projects['{proj_key}'].disabledMcpjsonServers 移除 vshell")

    if not found:
        print(f"  ℹ  ~/.claude.json 中未找到 vshell MCP 配置")
        return False

    data["projects"] = projects
    claude_json.write_text(
        json.dumps(data, indent=2, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )
    print(f"  ✓ 已更新 {claude_json}")
    return True


def unregister_from_settings():
    """从 .claude/settings.json 中移除 vshell MCP 配置"""
    settings_json = Path.home() / ".claude" / "settings.json"
    if not settings_json.exists():
        return False

    try:
        settings = json.loads(settings_json.read_text(encoding="utf-8"))
        mcp = settings.get("mcpServers", {})
        if "vshell" not in mcp:
            return False
        del mcp["vshell"]
        # 如果 mcpServers 为空了就删掉整个键
        if mcp:
            settings["mcpServers"] = mcp
        else:
            settings.pop("mcpServers", None)
        settings_json.write_text(
            json.dumps(settings, indent=2, ensure_ascii=False) + "\n",
            encoding="utf-8",
        )
        print(f"  ✓ 已从 settings.json 移除 vshell MCP 配置")
        return True
    except Exception as e:
        print(f"  ⚠ 清理 settings.json 失败: {e}")
        return False


def unregister_from_mcp_json():
    """从 .claude/mcp.json 中移除 vshell MCP 配置"""
    mcp_json = Path.home() / ".claude" / "mcp.json"
    if not mcp_json.exists():
        return False

    try:
        data = json.loads(mcp_json.read_text(encoding="utf-8"))
        mcp = data.get("mcpServers", {})
        if "vshell" not in mcp:
            return False
        del mcp["vshell"]
        data["mcpServers"] = mcp
        mcp_json.write_text(
            json.dumps(data, indent=2, ensure_ascii=False) + "\n",
            encoding="utf-8",
        )
        print(f"  ✓ 已从 mcp.json 移除 vshell MCP 配置")
        return True
    except Exception as e:
        print(f"  ⚠ 清理 mcp.json 失败: {e}")
        return False


def uninstall():
    """完整卸载 vshell MCP（仅移除配置，保留服务端文件）"""
    print(f"\n  ──────────────────────────────────────────")
    print(f"  [Uninstall] Vshell MCP")
    print(f"  ──────────────────────────────────────────")

    r1 = unregister_from_claude_json()
    r2 = unregister_from_settings()
    r3 = unregister_from_mcp_json()

    if r1 or r2 or r3:
        print(f"\n  [OK] 卸载完成！服务端文件保留在:")
        print(f"     {Path(__file__).resolve().parent}")
    else:
        print(f"\n  [i] 未发现 vshell MCP 配置，无需卸载")

    print(f"  [!] 重启新会话后生效（当前会话的 vshell_* 工具仍可用）")
    print(f"  [!] 服务端文件未删除，随时可重装")
    print()
    show_reinstall_guide()


def show_reinstall_guide():
    """显示重装指引"""
    server_path = Path(__file__).resolve().parent / "server.py"
    print(f"  ──────────────────────────────────────────")
    print(f"  [Reinstall] 重装指引")
    print(f"  ──────────────────────────────────────────")
    print(f"")
    print(f"  方式 A — 一键重装（交互式）:")
    print(f"    python vshell_config.py --reinstall")
    print(f"")
    print(f"  方式 B — 登录 + 写入 mcp.json:")
    print(f"    python vshell_config.py --url http://<IP>:<PORT> --write-mcp")
    print(f"")
    print(f"  方式 C — 手动编辑 ~/.claude.json:")
    print(f'    找到 projects."C:/Users/Administrator".mcpServers, 添加:')
    print(f'    "vshell": {{')
    print(f'      "type": "stdio",')
    print(f'      "command": "python",')
    print(f'      "args": ["{server_path}"],')
    print(f'      "env": {{}}')
    print(f'    }}')
    print(f"")
    print(f"  方式 D — 写入 settings.json:")
    print(f"    python vshell_config.py --write-claude")
    print(f"")
    print(f"  [!] 无论哪种方式，修改后需重启 Claude Code 生效")
    print(f"  [!] 验证: 重启后输入 /mcp 检查 vshell_* 工具是否可用")
    print(f"")


def reinstall(args):
    """一键重装：卸载旧配置 → 登录 → 写入项目级 mcpServers"""
    print(f"\n  ──────────────────────────────────────────")
    print(f"  [Reinstall] Step 1/3 — 卸载旧配置")
    print(f"  ──────────────────────────────────────────")
    unregister_from_claude_json()
    unregister_from_settings()
    unregister_from_mcp_json()

    print(f"\n  ──────────────────────────────────────────")
    print(f"  [Reinstall] Step 2/3 — 登录获取 Token")
    print(f"  ──────────────────────────────────────────")

    vshell_url = args.url or get_input("Vshell 地址", "http://192.168.80.138:8082")
    username = args.username or get_input("用户名", "admin")
    password = args.password or get_input("密码", "qwe123qwe")

    print(f"\n  目标: {vshell_url}  用户: {username}")

    token, basic = login(vshell_url, username, password)
    if not token:
        print("\n  [!] 重装失败：认证失败")
        sys.exit(1)

    print(f"\n  ──────────────────────────────────────────")
    print(f"  [Reinstall] Step 3/3 — 写入项目级 mcpServers")
    print(f"  ──────────────────────────────────────────")

    # ★ 写入项目级 mcpServers（.claude.json → projects → mcpServers）
    #    不走 mcp.json，不依赖 enabledMcpjsonServers，重启即生效
    register_project_mcp(vshell_url, token, basic=basic)

    print(f"\n  [OK] 重装完成！")
    print(f"  ✅ 配置已写入 .claude.json → projects → mcpServers")
    print(f"  [!] 请重启 Claude Code 生效")
    print(f"  [!] 验证: 重启后输入 /mcp 检查 vshell_* 工具")
    print()


def main():
    banner()

    parser = argparse.ArgumentParser(description="Vshell MCP 一键认证配置工具")
    parser.add_argument("--url", help="Vshell 地址, 如 http://192.168.80.138:8082")
    parser.add_argument("--username", help="登录用户名")
    parser.add_argument("--password", help="登录密码")
    parser.add_argument("--output", "-o", help="输出路径（默认仅打印）")
    parser.add_argument("--write-claude", action="store_true",
                        help="直接写入 .claude/settings.json")
    parser.add_argument("--write-mcp", action="store_true",
                        help="[已弃用] 旧方案写入 .claude/mcp.json — 改用 --write-project")
    parser.add_argument("--write-project", action="store_true",
                        help="写入项目级 mcpServers (.claude.json → projects → mcpServers) [推荐]")
    parser.add_argument("--no-test", action="store_true",
                        help="跳过功能测试")
    parser.add_argument("--uninstall", action="store_true",
                        help="卸载 vshell MCP（仅删配置，保留服务端文件）")
    parser.add_argument("--reinstall", action="store_true",
                        help="一键重装：卸载旧配置 → 重新登录 → 写入项目级 mcpServers [推荐]")
    parser.add_argument("--fix-mcpjson", action="store_true",
                        help="仅修复 .claude.json 中 enabledMcpjsonServers（不登录/不写 mcp.json）")
    args = parser.parse_args()

    # ── 卸载模式 ──
    if args.uninstall:
        uninstall()
        return

    # ── 重装模式 ──
    if args.reinstall:
        reinstall(args)
        return

    # ── 修复 enabledMcpjsonServers 模式（v3.2） ──
    if args.fix_mcpjson:
        print(f"\n  ──────────────────────────────────────────")
        print(f"  [Fix] 修复 .claude.json enabledMcpjsonServers")
        print(f"  ──────────────────────────────────────────")
        register_enabled_mcpjson_server(enable=True)
        print(f"  [!] 请重启 Claude Code 生效")
        print()
        return

    # ── 标准安装模式 ──
    vshell_url = args.url or get_input("Vshell 地址", "http://192.168.80.138:8082")
    username = args.username or get_input("用户名", "admin")
    password = args.password or get_input("密码", "qwe123qwe")

    print(f"\n  ──────────────────────────────────────────")
    print(f"  目标: {vshell_url}")
    print(f"  用户: {username}")
    print(f"  ──────────────────────────────────────────")

    # 登录
    token, basic = login(vshell_url, username, password)
    if not token:
        print("\n  [!] 认证失败，请检查地址/账号/密码")
        sys.exit(1)

    # 生成配置
    if args.write_project:
        print(f"\n  ──────────────────────────────────────────")
        print(f"  [Install] 写入项目级 mcpServers")
        print(f"  ──────────────────────────────────────────")
        register_project_mcp(vshell_url, token, basic=basic)
    elif args.write_claude:
        output_path = Path.home() / ".claude" / "settings.json"
        generate_config(vshell_url, token, basic, output_path)
    elif args.write_mcp:
        print(f"\n  ⚠ [Deprecated] --write-mcp 已弃用，建议改用 --write-project")
        print(f"  继续写入 mcp.json...")
        mcp_path = Path.home() / ".claude" / "mcp.json"
        register_mcp(vshell_url, token, mcp_path, basic=basic)
        register_enabled_mcpjson_server()
    elif args.output:
        output_path = args.output
        generate_config(vshell_url, token, basic, output_path)

    # 功能测试
    if not args.no_test:
        test_connection(vshell_url, token, basic)

    # 快捷命令提示
    print(f"  ──────────────────────────────────────────")
    print(f"  [启动] MCP Server:")
    print(f"  ──────────────────────────────────────────")
    print(f"")
    print(f"    cd C:\\Users\\Administrator\\Desktop\\Vshell-mcp")
    print(f"    python server.py")
    print(f"")
    print(f"  或在 Claude Code 中直接调用 vshell_xxx 工具")
    print(f"  重新注册: python vshell_config.py --reinstall")
    print(f"  或:       python vshell_config.py --url http://<IP>:<PORT> --write-project")
    print(f"")


# ============================================================
# 🔄 Vshell MCP 重新注册流程
# ============================================================
#
# 当需要重新启用 Vshell MCP 时，按以下步骤操作：
#
# ── Step 1: 登录获取 Token ──────────────────────────────
#    python vshell_config.py --url http://<Vshell_IP>:<PORT>
#    # 交互输入 username / password 即可
#
# ── Step 2: 写入项目级 mcpServers ─────────────────────
#    方式 A — 脚本自动写入（推荐）：
#       python vshell_config.py --url http://<IP>:<PORT> --write-project
#
#    方式 B — 一键重装（卸载+登录+写入，一步到位）：
#       python vshell_config.py --reinstall
#
#    方式 C — 手动编辑 C:\Users\Administrator\.claude.json：
#      找到 projects."C:/Users/Administrator".mcpServers，添加：
#      "vshell": {
#        "type": "stdio",
#        "command": "python",
#        "args": ["C:\\Users\\Administrator\\Desktop\\Vshell-mcp\\server.py"],
#        "env": {
#          "VSHELL_URL": "http://<IP>:<PORT>",
#          "VSHELL_TOKEN": "<上一步获取的 Token>",
#          "VSHELL_BASICAUTH": "Basic <base64(username:password)>"
#        }
#      }
#
# ── Step 3: 重启 Claude Code ──────────────────────────
#    关闭当前 Claude Code 会话，重新启动。
#    项目级 mcpServers 在启动时自动加载（无需 enabledMcpjsonServers）。
#
# ── 验证 ─────────────────────────────────────────────────
#    启动后输入 /mcp 检查 vshell 工具是否可用。
#    或直接调用 vshell_list_clients 等工具。
#
# ⚠ 弃用提醒：mcp.json 方案已废弃（需要 enabledMcpjsonServers 手写，经常漏）
#   旧命令 python vshell_config.py --write-mcp 仍可用但不再推荐。
# ============================================================


def register_project_mcp(vshell_url, token, basic=None):
    """写入项目级 mcpServers（.claude.json → projects → mcpServers）

    ★ 推荐方案 — 不走 mcp.json，不依赖 enabledMcpjsonServers

    直接写入 ~/.claude.json 的 projects."C:/Users/Administrator".mcpServers，
    Claude Code 启动时自动加载，无需任何额外配置。
    """
    claude_json = Path.home() / ".claude.json"
    if not claude_json.exists():
        print(f"  ✗ 未找到 {claude_json}")
        return False

    try:
        data = json.loads(claude_json.read_text(encoding="utf-8"))
    except Exception as e:
        print(f"  ✗ 读取 {claude_json} 失败: {e}")
        return False

    # 构建 vshell MCP 配置
    _script_dir = Path(__file__).resolve().parent
    _server_path = str(_script_dir / "server.py")

    vshell_config = {
        "type": "stdio",
        "command": "python",
        "args": [_server_path],
        "env": {
            "VSHELL_URL": vshell_url.rstrip("/"),
            "VSHELL_TOKEN": token,
        },
    }
    if basic:
        vshell_config["env"]["VSHELL_BASICAUTH"] = basic

    # 写入 project 级 mcpServers
    projects = data.get("projects", {})
    written = False
    for proj_key, proj_val in projects.items():
        if not isinstance(proj_val, dict):
            continue
        # 匹配当前项目（以 C:/Users/Administrator 开头且不含 node_modules）
        if proj_key.startswith("C:/Users/Administrator") and "node_modules" not in proj_key:
            mcp = proj_val.setdefault("mcpServers", {})
            mcp["vshell"] = vshell_config
            proj_val["mcpServers"] = mcp
            written = True
            print(f"  ✓ 已写入 projects['{proj_key}'].mcpServers")

    if not written:
        # fallback: 强制写 C:/Users/Administrator
        if "C:/Users/Administrator" not in projects:
            projects["C:/Users/Administrator"] = {}
        proj = projects["C:/Users/Administrator"]
        mcp = proj.setdefault("mcpServers", {})
        mcp["vshell"] = vshell_config
        proj["mcpServers"] = mcp
        print(f"  ✓ 已创建并写入 projects['C:/Users/Administrator'].mcpServers")

    data["projects"] = projects
    claude_json.write_text(
        json.dumps(data, indent=2, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )
    print(f"  ✓ 已更新 {claude_json}")
    print(f"  ✓ 重启 Claude Code 后即可使用 vshell_* 工具")
    return True


def register_enabled_mcpjson_server(enable: bool = True):
    """管理 .claude.json 中 enabledMcpjsonServers 列表。

    v3.2 修复：Claude Code 新版需要 enabledMcpjsonServers 显式声明
    才从 mcp.json 加载对应 MCP Server，空数组 = 不加载任何 MCP。

    Args:
        enable: True=添加 vshell, False=移除 vshell
    """
    claude_json = Path.home() / ".claude.json"
    if not claude_json.exists():
        print(f"  ✗ 未找到 {claude_json}")
        return False

    try:
        data = json.loads(claude_json.read_text(encoding="utf-8"))
    except Exception as e:
        print(f"  ✗ 读取 {claude_json} 失败: {e}")
        return False

    projects = data.get("projects", {})
    found_project = False

    for proj_key, proj_val in projects.items():
        if not isinstance(proj_val, dict):
            continue

        enabled = proj_val.get("enabledMcpjsonServers", [])

        if enable:
            if "vshell" not in enabled:
                enabled.append("vshell")
                proj_val["enabledMcpjsonServers"] = enabled
                found_project = True
                print(f"  ✓ 已添加 vshell 到 projects['{proj_key}'].enabledMcpjsonServers")
            else:
                print(f"  ℹ  projects['{proj_key}'].enabledMcpjsonServers 已包含 vshell")
        else:
            if "vshell" in enabled:
                enabled.remove("vshell")
                proj_val["enabledMcpjsonServers"] = enabled
                found_project = True
                print(f"  ✓ 已从 projects['{proj_key}'].enabledMcpjsonServers 移除 vshell")
            else:
                print(f"  ℹ  projects['{proj_key}'] 中未找到 vshell 在 enabledMcpjsonServers")

    if not found_project:
        print(f"  ℹ  未找到需要修改的 project 条目")
        return False

    data["projects"] = projects
    claude_json.write_text(
        json.dumps(data, indent=2, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )
    print(f"  ✓ 已更新 {claude_json}")
    return True


def register_mcp(vshell_url, token, output_path=None, basic=None):
    """将 Vshell MCP 配置写入 .claude/mcp.json

    v3.2 修复：
      - args 改用绝对路径（不再用 -m vshell_mcp.server，解决连字符目录名问题）
      - 环境变量补上 VSHELL_BASICAUTH（server.py 需要双认证头）
    """
    # server.py 的绝对路径（与本脚本同目录）
    _script_dir = Path(__file__).resolve().parent
    _server_path = str(_script_dir / "server.py")

    env = {
        "VSHELL_URL": vshell_url.rstrip("/"),
        "VSHELL_TOKEN": token,
    }
    if basic:
        env["VSHELL_BASICAUTH"] = basic

    config = {
        "mcpServers": {
            "vshell": {
                "command": "python",
                "args": [_server_path],
                "env": env,
            }
        }
    }

    if output_path:
        output_path = Path(output_path)
        output_path.parent.mkdir(parents=True, exist_ok=True)
        existing = {}
        if output_path.exists():
            existing = json.loads(output_path.read_text(encoding="utf-8"))
        existing["mcpServers"] = existing.get("mcpServers", {})
        existing["mcpServers"]["vshell"] = config["mcpServers"]["vshell"]
        output_path.write_text(
            json.dumps(existing, indent=2, ensure_ascii=False) + "\n",
            encoding="utf-8",
        )
        print(f"\n  ✓ MCP 配置已写入: {output_path.resolve()}")
        print(f"  ⚠ 请重启 Claude Code 以使配置生效")
    else:
        print(f"\n  ──────────────────────────────────────────")
        print(f"  📋 MCP 配置（写入 .claude/mcp.json）")
        print(f"  ──────────────────────────────────────────")
        print()
        print(json.dumps(config, indent=2, ensure_ascii=False))
        print()

    return config


if __name__ == "__main__":
    main()
