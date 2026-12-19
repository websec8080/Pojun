package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	actool "github.com/Autumn-27/norma/tool"

	"github.com/chu0119/pojun/android"
)

// apkAnalyzeTool 暴露静态 APK 分析：解析 manifest（组件/权限/导出面）、签名、
// 拆分、URL/host/密钥线索。纯本地文件读取，无网络。
func (t *ToolSet) apkAnalyzeTool() actool.CoreTool {
	return readTool(
		"apk_analyze",
		"静态分析一个 APK 文件，返回确定性的安全面：应用信息（包名/版本/调试/明文流量/"+
			"备份/网络安全配置）、声明权限、组件（activity/service/receiver/provider，"+
			"含 exported 有效值与 intent-filter）、签名信息、拆分包、内置 URL/主机清单、"+
			"高置信密钥（google_api_key/aws/私钥/jwt/slack/github/stripe 等，只回预览与 SHA256，"+
			"不回原始值）。纯本地解析、无网络。路径须落在任务工作目录内（先把 APK 下载/上传进来）。",
		obj(map[string]any{
			"path": str("APK 文件路径（任务工作目录内，相对或绝对）"),
		}, "path"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("参数解析失败: " + err.Error()), nil
			}
			if a.Path == "" {
				return actool.Errorf("path 必填"), nil
			}
			target, err := t.codeAuditResolve(a.Path)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			info, err := os.Stat(target)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("APK 不存在：%s", a.Path)), nil
			}
			if info.IsDir() {
				return actool.Errorf(fmt.Sprintf("%s 是目录，请给 APK 文件路径", a.Path)), nil
			}
			surface, err := android.ParseAPK(target)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("apk_analyze 解析失败：%v（文件可能损坏或不是有效 APK）", err)), nil
			}
			return jsonResult(surface)
		},
	)
}
