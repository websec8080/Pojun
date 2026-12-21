#!/usr/bin/env python3
"""Vshell MCP 启动器：每次启动自动登录刷新 JWT，再以 stdio 方式启动 MCP。

环境变量：
  VSHELL_URL   面板地址，默认 http://127.0.0.1:8082
  VSHELL_USER  登录用户名，默认 admin
  VSHELL_PASS  登录密码，默认 VShell@2026!
"""
import json
import os
import sys
import urllib.request

BASE = os.environ.get("VSHELL_URL", "http://127.0.0.1:8082").rstrip("/")
USER = os.environ.get("VSHELL_USER", "admin")
PWD = os.environ.get("VSHELL_PASS", "VShell@2026!")

req = urllib.request.Request(
    BASE + "/api/login",
    data=json.dumps({"username": USER, "password": PWD}).encode("utf-8"),
    headers={"Content-Type": "application/json"},
)
token = json.loads(urllib.request.urlopen(req, timeout=10).read())["result"]["token"]

# server.py 在 import 时读取并缓存这两个变量，必须在 import 之前写入
os.environ["VSHELL_TOKEN"] = token
os.environ.setdefault("VSHELL_BASICAUTH", "")

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import server  # noqa: E402

server.main()
