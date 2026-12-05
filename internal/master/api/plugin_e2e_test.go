package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// 插件加载链路的实机联调用例：打真实 master 与真实文件节点/被控端。
//
// 用法：
//
//	export XT_PLUGIN_E2E=1
//	export XT_MASTER_URL=http://192.168.178.155:8080/api/v1
//	export XT_TOKEN=<控制台会话令牌>
//	export XT_HOST_ID=<在线 Windows x64 主机 id>
//	export XT_PLUGIN_ID=<插件元数据 id>
//	export XT_FILEWORKER=<文件管理节点名>
//	# 可选：BOF 参数对象 JSON，缺省 {}
//	export XT_PLUGIN_PARAMS='{"target":"cmd.exe"}'
//	go test ./internal/master/api/ -run TestPluginLiveE2E -v -count=1
//
// 不设置 XT_PLUGIN_E2E 时整个用例跳过。用例做四件事：
//  1. 缺文件节点：断言 400 且提示「请先选择文件管理节点」；
//  2. 正常加载：断言接口返回任务标识；
//  3. 轮询主机任务日志，等 0xA8 结果回写；
//  4. 打印结果，便于人工核对插件输出。
func TestPluginLiveE2E(t *testing.T) {
	if os.Getenv("XT_PLUGIN_E2E") != "1" {
		t.Skip("未设置 XT_PLUGIN_E2E=1，跳过实机联调")
	}
	base := strings.TrimSuffix(os.Getenv("XT_MASTER_URL"), "/")
	token := os.Getenv("XT_TOKEN")
	hostID := os.Getenv("XT_HOST_ID")
	pluginID := os.Getenv("XT_PLUGIN_ID")
	fileworker := os.Getenv("XT_FILEWORKER")
	if base == "" || token == "" || hostID == "" || pluginID == "" || fileworker == "" {
		t.Fatal("需要 XT_MASTER_URL / XT_TOKEN / XT_HOST_ID / XT_PLUGIN_ID / XT_FILEWORKER 全部环境变量")
	}
	params := map[string]any{}
	if raw := strings.TrimSpace(os.Getenv("XT_PLUGIN_PARAMS")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &params); err != nil {
			t.Fatalf("XT_PLUGIN_PARAMS 不是合法 JSON：%v", err)
		}
	}

	// 1. 缺文件节点：必须在铸凭据/下发之前被拒绝。
	missingBody, _ := json.Marshal(map[string]any{
		"hostid": hostID, "pluginid": pluginID, "params": params,
	})
	var missingRsp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	postE2E(t, base+"/c2/loadplugin", token, missingBody, &missingRsp)
	if missingRsp.Code != 400 || !strings.Contains(missingRsp.Message, "请先选择文件管理节点") {
		t.Fatalf("缺文件节点未被拒绝：code=%d message=%s", missingRsp.Code, missingRsp.Message)
	}
	t.Logf("缺文件节点响应：code=%d message=%s", missingRsp.Code, missingRsp.Message)

	// 2. 正常加载。
	body, _ := json.Marshal(map[string]any{
		"hostid": hostID, "pluginid": pluginID, "fileworker": fileworker, "params": params,
	})
	var loadRsp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		TaskId  string `json:"task_id"`
	}
	postE2E(t, base+"/c2/loadplugin", token, body, &loadRsp)
	t.Logf("插件加载响应：code=%d message=%s task_id=%s", loadRsp.Code, loadRsp.Message, loadRsp.TaskId)
	if loadRsp.Code != 200 {
		t.Fatalf("插件加载未受理：code=%d message=%s", loadRsp.Code, loadRsp.Message)
	}
	if loadRsp.TaskId == "" {
		t.Fatalf("响应缺少 task_id：%+v", loadRsp)
	}

	// 3. 等后端回报 0xA8 结果（插件小，通常一个心跳内完成）。
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		var logRsp struct {
			Code int `json:"code"`
			Data []struct {
				Id      string `json:"id"`
				Type    string `json:"type"`
				Summary string `json:"summary"`
				Result  string `json:"result"`
			} `json:"data"`
		}
		logBody, _ := json.Marshal(map[string]any{"id": hostID, "type": "0xA8"})
		postE2E(t, base+"/c2/gettasklog", token, logBody, &logRsp)
		for _, item := range logRsp.Data {
			if item.Type != "0xA8" || item.Result == "" {
				continue
			}
			if loadRsp.TaskId != "" && item.Id != loadRsp.TaskId {
				continue
			}
			t.Logf("0xA8 结果：%s（摘要：%s）", item.Result, item.Summary)
			if strings.Contains(item.Result, "加载失败") || strings.Contains(item.Result, "不支持") {
				t.Fatalf("插件执行失败：%s", item.Result)
			}
			return
		}
		time.Sleep(3 * time.Second)
	}
	t.Fatal("等待 0xA8 结果超时")
}
