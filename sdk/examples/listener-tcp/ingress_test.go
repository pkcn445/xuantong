package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"xuantong/sdk/beaconsdk"
	pb "xuantong/sdk/proto"
)

// TestIngressBeaconLifecycle 用示例线协议走一遍后门生命周期：
// hello 上线 → SendCommand 入队 0xA1 与未知类型 → 逐条 poll 领取 → result
// 按 (host_id, token) 回写 → GetTaskResults 读回 → 断连标记离线。
func TestIngressBeaconLifecycle(t *testing.T) {
	svc := newService()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go svc.serveBeacon(conn)
		}
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	enc := json.NewEncoder(conn)
	scanner := bufio.NewScanner(conn)

	// hello：上线登记（caps 原样透传）。
	host := beaconsdk.HostInfo{
		BeaconId: "e2e-host-1", Hostname: "e2e", Username: "root",
		OsType: "linux", Cpu: "amd64", SleepTime: "5", Current_Process: "4242",
		Caps: "proc_list_v2,proc_kill_v1,file_cred_v1,file_proto_v2",
	}
	if err := enc.Encode(wireIn{Kind: "hello", Host: host}); err != nil {
		t.Fatal(err)
	}
	if got := readKind(t, scanner); got != "ok" {
		t.Fatalf("hello 应答：%s", got)
	}

	// 经 RPC 入口注入两条任务（不解析内容，与 master 下发同路径）。
	ack1, err := svc.SendCommand(nil, &pb.SendCommandReq{HostId: host.BeaconId, Type: "0xA1", Content: "id", Operator: "tester"})
	if err != nil || !ack1.GetOk() {
		t.Fatalf("0xA1 入队失败：%v %v", ack1, err)
	}
	ack2, err := svc.SendCommand(nil, &pb.SendCommandReq{HostId: host.BeaconId, Type: "0xE7", Content: "??", Operator: "tester"})
	if err != nil || !ack2.GetOk() {
		t.Fatalf("未知类型入队失败：%v %v", ack2, err)
	}

	// poll：按序领取第一条（0xA1），令牌原样带出。
	task := pollTask(t, enc, scanner)
	if task.Type != beaconsdk.TaskCommand || task.Content != "id" || task.Time == 0 {
		t.Fatalf("0xA1 领取不符：%+v", task)
	}
	token := task.Time
	if err := enc.Encode(wireIn{Kind: "result", Result: beaconsdk.Result{ID: task.ID, Time: token, Result: "uid=0(root)"}}); err != nil {
		t.Fatal(err)
	}
	if got := readKind(t, scanner); got != "ok" {
		t.Fatalf("result 应答：%s", got)
	}

	// poll：领取第二条（未知类型），beacon 侧按契约回「不支持该功能」。
	task2 := pollTask(t, enc, scanner)
	if task2.Type != beaconsdk.TaskType("0xE7") {
		t.Fatalf("未知类型任务领取不符：%+v", task2)
	}
	if err := enc.Encode(wireIn{Kind: "result", Result: beaconsdk.Result{ID: task2.ID, Time: task2.Time, Result: beaconsdk.UnsupportedNotice}}); err != nil {
		t.Fatal(err)
	}
	if got := readKind(t, scanner); got != "ok" {
		t.Fatalf("result 应答：%s", got)
	}

	// 结果按 (host_id, token) 精确回写。
	list, err := svc.GetTaskResults(nil, &pb.TaskQueryReq{HostId: host.BeaconId})
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]string{}
	for _, r := range list.GetResults() {
		results[r.GetType()] = r.GetResult()
	}
	if results["0xA1"] != "uid=0(root)" {
		t.Fatalf("0xA1 结果回写不符：%q", results["0xA1"])
	}
	if results["0xE7"] != beaconsdk.UnsupportedNotice {
		t.Fatalf("未知类型降级回报不符：%q", results["0xE7"])
	}

	// 空队列：poll 回 none。
	_ = enc.Encode(wireIn{Kind: "poll"})
	if got := readKind(t, scanner); got != "none" {
		t.Fatalf("空队列应回 none，得到 %s", got)
	}

	// 断连后主机标记离线、记录保留。
	_ = conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		svc.mu.Lock()
		h := svc.hosts[host.BeaconId]
		online := h != nil && h.info.GetOnline()
		svc.mu.Unlock()
		if h != nil && !online {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("断连后主机未标记离线")
}

// pollTask 发 poll 并取回任务帧（none 视为失败）。
func pollTask(t *testing.T, enc *json.Encoder, scanner *bufio.Scanner) beaconsdk.Task {
	t.Helper()
	if err := enc.Encode(wireIn{Kind: "poll"}); err != nil {
		t.Fatal(err)
	}
	if !scanner.Scan() {
		t.Fatal("连接关闭")
	}
	var out wireOut
	if err := json.Unmarshal(scanner.Bytes(), &out); err != nil {
		t.Fatalf("坏帧：%v（%s）", err, scanner.Text())
	}
	if out.Kind != "task" || out.Task == nil {
		t.Fatalf("期望任务帧，得到：%s（%s）", out.Kind, scanner.Text())
	}
	return *out.Task
}

// readKind 读一帧并返回 kind。
func readKind(t *testing.T, scanner *bufio.Scanner) string {
	t.Helper()
	if !scanner.Scan() {
		t.Fatal("连接关闭")
	}
	var out wireOut
	if err := json.Unmarshal(scanner.Bytes(), &out); err != nil {
		t.Fatalf("坏帧：%v（%s）", err, fmt.Sprint(scanner.Text()))
	}
	return out.Kind
}
