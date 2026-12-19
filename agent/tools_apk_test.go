package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 空 path 必须在参数校验层拦下，而不是去撞路径解析。
func TestAPKAnalyzeRequiresPath(t *testing.T) {
	ts := &ToolSet{}
	res, err := ts.apkAnalyzeTool().Call(context.Background(), json.RawMessage(`{}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Flatten(), "path 必填") {
		t.Fatalf("空 path 未拦截：%s", res.Flatten())
	}
}

// 路径必须落在任务工作目录内：越界绝对路径在读取前被拒。
func TestAPKAnalyzeRejectsEscape(t *testing.T) {
	ts := &ToolSet{runDir: filepath.Join(t.TempDir(), "tasks", "1", "i0")}
	if err := os.MkdirAll(ts.runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := ts.apkAnalyzeTool().Call(context.Background(),
		json.RawMessage(`{"path":"/etc/passwd"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Flatten(), "任务工作目录") {
		t.Fatalf("越界路径未拦截：%s", res.Flatten())
	}
}

// 目录路径应给出可操作的错误，而不是被 ParseAPK 吃掉。
func TestAPKAnalyzeRejectsDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks", "1", "i0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ts := &ToolSet{runDir: dir}
	res, err := ts.apkAnalyzeTool().Call(context.Background(),
		json.RawMessage(`{"path":"./"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Flatten(), "目录") {
		t.Fatalf("目录路径未给出可操作错误：%s", res.Flatten())
	}
}
