package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 注入链路的实机联调用例：打真实的 master（平台可跑在测试虚拟机，被控端跑在 Windows）。
//
// 用法（在被控端或能访问 master 的机器上）：
//
//	export XT_INJECT_E2E=1
//	export XT_MASTER_URL=http://192.168.178.155:8080/app/api/v1
//	export XT_TOKEN=<控制台会话令牌>
//	export XT_HOST_ID=<目标主机 id>
//	export XT_PID=<目标进程 PID>
//	export XT_FILEWORKER=<文件管理节点名>
//	go test ./internal/master/api/ -run TestInjectLiveE2E -v -count=1
//
// 不设置 XT_INJECT_E2E 时整个用例跳过，不影响常规单测。
//
// 用例做三件事：
//  1. 调 /c2/inject 触发注入，断言接口返回「已受理」；
//  2. 轮询 /c2/gettasklog，等后端回报 0xB4 的执行结果；
//  3. 打印结果，便于人工核对「注入进了哪个 PID」。
func TestInjectLiveE2E(t *testing.T) {
	if os.Getenv("XT_INJECT_E2E") != "1" {
		t.Skip("未设置 XT_INJECT_E2E=1，跳过实机联调")
	}
	base := strings.TrimSuffix(os.Getenv("XT_MASTER_URL"), "/")
	token := os.Getenv("XT_TOKEN")
	hostID := os.Getenv("XT_HOST_ID")
	fileworker := os.Getenv("XT_FILEWORKER")
	pidText := os.Getenv("XT_PID")
	if base == "" || token == "" || hostID == "" || fileworker == "" || pidText == "" {
		t.Fatal("需要 XT_MASTER_URL / XT_TOKEN / XT_HOST_ID / XT_PID / XT_FILEWORKER 全部环境变量")
	}
	pid, err := strconv.Atoi(pidText)
	if err != nil {
		t.Fatalf("XT_PID 不是数字：%v", err)
	}

	// 1. 触发注入
	// 请求体的 pid 是字符串（控制台与 MCP 都按字符串下发），不能传 JSON 数字：
	// 后端 injectParams.Pid 是 string，传数字会绑定失败并返回「参数错误」。
	body, _ := json.Marshal(map[string]any{
		"id":         hostID,
		"pid":        strconv.Itoa(pid),
		"fileworker": fileworker,
	})
	var injectRsp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	postE2E(t, base+"/c2/inject", token, body, &injectRsp)
	t.Logf("注入接口响应：code=%d message=%s", injectRsp.Code, injectRsp.Message)
	if injectRsp.Code != 200 {
		t.Fatalf("注入未受理：code=%d message=%s", injectRsp.Code, injectRsp.Message)
	}
	if !strings.Contains(injectRsp.Message, "已受理") {
		t.Fatalf("期望受理提示，实际：%s", injectRsp.Message)
	}

	// 2. 等后端回报 0xB4 结果（现场生成要编译，可能耗时数分钟）
	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		var logRsp struct {
			Code int `json:"code"`
			Data []struct {
				Type    string `json:"type"`
				Action  string `json:"action"`
				Summary string `json:"summary"`
				Result  string `json:"result"`
			} `json:"data"`
		}
		body, _ := json.Marshal(map[string]any{"id": hostID, "type": "0xB4"})
		postE2E(t, base+"/c2/gettasklog", token, body, &logRsp)
		for _, item := range logRsp.Data {
			if item.Type != "0xB4" || item.Result == "" {
				continue
			}
			t.Logf("0xB4 结果：%s（摘要：%s）", item.Result, item.Summary)
			if !strings.Contains(item.Result, "已向 PID") {
				t.Fatalf("注入未成功：%s", item.Result)
			}
			return
		}
		time.Sleep(5 * time.Second)
	}
	t.Fatal("等待 0xB4 结果超时（现场生成 + 后端取回可能耗时较长）")
}

// postE2E 带会话令牌 POST 一个 JSON 请求并解析响应。
func postE2E(t *testing.T, url, token string, body []byte, out any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("构造请求失败：%v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s 失败：%v", url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应失败：%v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s 返回 HTTP %d：%s", url, resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, raw)
	}
}

// TestInjectLiveE2ERejectsMissingFileNode 断言不带文件节点时接口直接拒绝，
// 不受理、更不会下发任务。用于实机确认参数校验生效。
func TestInjectLiveE2ERejectsMissingFileNode(t *testing.T) {
	if os.Getenv("XT_INJECT_E2E") != "1" {
		t.Skip("未设置 XT_INJECT_E2E=1，跳过实机联调")
	}
	base := strings.TrimSuffix(os.Getenv("XT_MASTER_URL"), "/")
	token := os.Getenv("XT_TOKEN")
	hostID := os.Getenv("XT_HOST_ID")
	if base == "" || token == "" || hostID == "" {
		t.Fatal("需要 XT_MASTER_URL / XT_TOKEN / XT_HOST_ID 环境变量")
	}
	body, _ := json.Marshal(map[string]any{"id": hostID, "pid": os.Getenv("XT_PID")})
	var rsp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	postE2E(t, base+"/c2/inject", token, body, &rsp)
	fmt.Println(rsp.Message)
	if rsp.Code != 400 {
		t.Fatalf("缺少文件节点应被拒绝：code=%d message=%s", rsp.Code, rsp.Message)
	}
}
