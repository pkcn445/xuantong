package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"

	"xuantong/sdk/beaconsdk"
)

// TestHostInfoDeclaresOnlyImplementedCaps 守护「如实声明 caps」：示例只实现
// 0xA1 与 0xA5/0xA6，因此只能上报文件面两项；声明了没实现的进程 / 终端 /
// 转发能力会让 master 下发后门执行不了的任务。
func TestHostInfoDeclaresOnlyImplementedCaps(t *testing.T) {
	h := hostInfo(5)
	if h.Caps != "file_cred_v1,file_proto_v2" {
		t.Fatalf("示例 caps 应只含文件面两项，实际 %q", h.Caps)
	}
	for _, unsupported := range []string{
		beaconsdk.CapProcListV2,
		beaconsdk.CapProcKillV1,
		beaconsdk.CapProcInjectV1,
		beaconsdk.CapProcCloneV1,
		beaconsdk.CapDPKeyV1,
		beaconsdk.CapProxyStreamKeyV1,
		beaconsdk.CapDataCipherV3,
	} {
		if beaconsdk.HasCaps(h.Caps, unsupported) {
			t.Errorf("示例未实现 %s，不得声明", unsupported)
		}
	}
}

// TestRunGuardedCarriesTokenAndSleep 守护结果信封：令牌原样回带、0x002 的结果
// 携带新的 sleep（监听器据此刷新在线窗口）。
func TestRunGuardedCarriesTokenAndSleep(t *testing.T) {
	sleep := 5
	task := beaconsdk.Task{
		ID: "task-1", Type: beaconsdk.TaskSetSleep, Time: 1730000000123456789, Content: "7",
	}
	result := runGuarded(task, config{}, &sleep)
	if result.ID != task.ID || result.Time != task.Time {
		t.Fatalf("结果未原样回带令牌：%+v", result)
	}
	if sleep != 7 || result.Sleep != 7 {
		t.Fatalf("0x002 后的 sleep 不符：sleep=%d result.Sleep=%d", sleep, result.Sleep)
	}
}

// TestExecuteUnknownTaskReturnsUnsupported 守护未知任务类型的降级文案。
func TestExecuteUnknownTaskReturnsUnsupported(t *testing.T) {
	sleep := 5
	got := execute(beaconsdk.Task{Type: beaconsdk.TaskType("0xE7")}, config{}, &sleep)
	if got != beaconsdk.UnsupportedNotice {
		t.Fatalf("未知类型应回 %q，实际 %q", beaconsdk.UnsupportedNotice, got)
	}
}

// TestExecuteCommand 走一遍 0xA1 的最小闭环（跨平台）。
func TestExecuteCommand(t *testing.T) {
	sleep := 5
	got := execute(beaconsdk.Task{Type: beaconsdk.TaskCommand, Content: "echo beaconsdk-ok"}, config{}, &sleep)
	if !strings.Contains(got, "beaconsdk-ok") {
		t.Fatalf("0xA1 回显不符：%q", got)
	}
}

// TestBeaconIDStable 守护 beacon_id 的跨重启稳定性（同一输入两次派生一致）。
func TestBeaconIDStable(t *testing.T) {
	if a, b := beaconsdkHostID(), beaconsdkHostID(); a == "" || a != b {
		t.Fatalf("beacon_id 不稳定：%q != %q", a, b)
	}
}

// TestRunLoopConsumesAcks 用假监听器验证示例线协议严格一问一答：
// hello → ok → poll → task → result → ok → poll ……
// 如果 runLoop 不消费 hello/result 的 ok，poll 会读到迟到的应答并错位。
func TestRunLoopConsumesAcks(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	serverErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		scanner := bufio.NewScanner(conn)
		enc := json.NewEncoder(conn)
		read := func() (wireOut, error) {
			if !scanner.Scan() {
				return wireOut{}, fmt.Errorf("连接关闭")
			}
			var in wireOut
			if err := json.Unmarshal(scanner.Bytes(), &in); err != nil {
				return wireOut{}, err
			}
			return in, nil
		}

		in, err := read()
		if err != nil || in.Kind != "hello" {
			serverErr <- fmt.Errorf("期望 hello，得到 %+v（%v）", in, err)
			return
		}
		_ = enc.Encode(wireIn{Kind: "ok"})

		in, err = read()
		if err != nil || in.Kind != "poll" {
			serverErr <- fmt.Errorf("期望 poll，得到 %+v（%v）", in, err)
			return
		}
		_ = enc.Encode(wireIn{Kind: "task", Task: &beaconsdk.Task{
			ID: "t1", Type: beaconsdk.TaskCommand, Time: 111, Content: "echo beaconsdk-ok",
		}})

		res, err := read()
		if err != nil || res.Kind != "result" || res.Result.Time != 111 ||
			!strings.Contains(res.Result.Result, "beaconsdk-ok") {
			serverErr <- fmt.Errorf("0xA1 结果不符：%+v（%v）", res, err)
			return
		}
		_ = enc.Encode(wireIn{Kind: "ok"})

		in, err = read()
		if err != nil || in.Kind != "poll" {
			serverErr <- fmt.Errorf("期望第二次 poll，得到 %+v（%v）", in, err)
			return
		}
		_ = enc.Encode(wireIn{Kind: "task", Task: &beaconsdk.Task{
			ID: "t2", Type: beaconsdk.TaskType("0xE7"), Time: 222,
		}})

		res, err = read()
		if err != nil || res.Kind != "result" || res.Result.Time != 222 ||
			res.Result.Result != beaconsdk.UnsupportedNotice {
			serverErr <- fmt.Errorf("未知类型降级不符：%+v（%v）", res, err)
			return
		}
		_ = enc.Encode(wireIn{Kind: "ok"})

		// 读到下一轮 poll 后断开，让 runLoop 以连接关闭收尾。
		_, _ = read()
		serverErr <- nil
	}()

	sleep := 1
	if err := runLoop(config{addr: ln.Addr().String(), interval: 1}, &sleep); err == nil {
		t.Fatal("连接断开后 runLoop 应返回错误")
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
}

// TestExecFileDispatch 断言 0xB2 进入执行分支（而不是回「不支持该功能」）。
func TestExecFileDispatch(t *testing.T) {
	sleep := 1
	got := execute(beaconsdk.Task{Type: beaconsdk.TaskExecFile, Content: "/definitely/not/a/binary|"}, config{}, &sleep)
	if got == beaconsdk.UnsupportedNotice {
		t.Fatalf("0xB2 不应回落为不支持：%q", got)
	}
	if !strings.Contains(got, "退出状态") && !strings.Contains(got, "执行失败") {
		t.Fatalf("0xB2 结果应包含执行失败说明：%q", got)
	}
}
