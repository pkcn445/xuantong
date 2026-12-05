package termrelay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// fakeTerminal 起一个伪终端端点：校验操作员凭证，按 handler 处理帧。
func fakeTerminal(t *testing.T, handler func(conn *websocket.Conn)) string {
	t.Helper()
	up := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		handler(conn)
	}))
	t.Cleanup(srv.Close)
	return "ws://" + srv.Listener.Addr().String()
}

// echoTerminal 回显输入（模拟终端输出）。
func echoTerminal(conn *websocket.Conn) {
	for {
		mt, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if mt != websocket.TextMessage {
			continue
		}
		if string(msg) == "exit" {
			return
		}
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte("out:"+string(msg)))
	}
}

func testMeta() Meta {
	return Meta{Kind: KindPTY, KeyID: "k1", Username: "alice", HostID: "host-1", NodeName: "pty-a"}
}

// TestDialAndExec 覆盖拨号、执行与输出采集。
func TestDialAndExec(t *testing.T) {
	addr := fakeTerminal(t, echoTerminal)
	r, err := Dial(testMeta(), addr, "secret-token")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer r.Close()

	out, err := r.Exec("ls -la", 2000, 0)
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if !strings.Contains(out, "out:ls -la") {
		t.Fatalf("未采集到命令输出：%q", out)
	}
}

// TestDialCredentialRejected 凭证无效时拨号失败。
func TestDialCredentialRejected(t *testing.T) {
	addr := fakeTerminal(t, echoTerminal)
	if _, err := Dial(testMeta(), addr, "wrong-token"); err == nil {
		t.Fatal("无效凭证应拨号失败")
	}
	if _, err := Dial(testMeta(), "", "secret-token"); err == nil {
		t.Fatal("地址为空应拨号失败")
	}
}

// TestReadReplay 覆盖 nc 侧挂载即回放：连接后立刻有输出可读。
func TestReadReplay(t *testing.T) {
	addr := fakeTerminal(t, func(conn *websocket.Conn) {
		_ = conn.WriteMessage(websocket.BinaryMessage, []byte("history-line\n"))
		echoTerminal(conn)
	})
	r, err := Dial(testMeta(), addr, "secret-token")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer r.Close()

	out, err := r.Read(2000, 0)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if !strings.Contains(out, "history-line") {
		t.Fatalf("未读到回放内容：%q", out)
	}
	// 已读过的内容不重复返回。
	out, err = r.Read(200, 0)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if out != "" {
		t.Fatalf("已消费的内容不应重复返回：%q", out)
	}
}

// TestExecSerial 同一中转上的并发 exec 不交错。
func TestExecSerial(t *testing.T) {
	addr := fakeTerminal(t, echoTerminal)
	r, err := Dial(testMeta(), addr, "secret-token")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer r.Close()

	var wg sync.WaitGroup
	results := make([]string, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out, err := r.Exec("cmd", 2000, 0)
			if err != nil {
				return
			}
			results[i] = out
		}(i)
	}
	wg.Wait()
	for i, out := range results {
		if !strings.Contains(out, "out:cmd") {
			t.Fatalf("并发执行的结果不完整（第 %d 条）：%q", i, out)
		}
	}
}

// TestCloseAndLimits 覆盖关闭语义与规模上限。
func TestCloseAndLimits(t *testing.T) {
	addr := fakeTerminal(t, echoTerminal)
	m := NewManager()
	m.Limits(2, 3, time.Minute)

	r1, err := m.Open(testMeta(), addr, "secret-token")
	if err != nil {
		t.Fatalf("开中转失败：%v", err)
	}
	if _, err := m.Open(testMeta(), addr, "secret-token"); err != nil {
		t.Fatalf("开第二条中转失败：%v", err)
	}
	// 单 key 上限。
	if _, err := m.Open(testMeta(), addr, "secret-token"); err == nil {
		t.Fatal("超过单 key 上限应被拒绝")
	}
	// 别的 key 不受单 key 上限约束，但受全局上限约束。
	other := testMeta()
	other.KeyID = "k2"
	if _, err := m.Open(other, addr, "secret-token"); err != nil {
		t.Fatalf("另一把 key 开中转失败：%v", err)
	}
	if _, err := m.Open(other, addr, "secret-token"); err == nil {
		t.Fatal("超过全局上限应被拒绝")
	}

	// 归属校验：别的 key 取不到。
	if _, err := m.Get("k2", r1.ID); err == nil {
		t.Fatal("跨 key 取中转应失败")
	}
	if _, err := m.Get("k1", r1.ID); err != nil {
		t.Fatalf("本 key 取中转失败：%v", err)
	}

	// 关闭后失效。
	if err := m.Close("k1", r1.ID); err != nil {
		t.Fatalf("关闭失败：%v", err)
	}
	if _, err := m.Get("k1", r1.ID); err == nil {
		t.Fatal("关闭后中转应失效")
	}
	if list := m.List("k1"); len(list) != 1 {
		t.Fatalf("列表条数不对：%d", len(list))
	}
}

// TestSweepIdle 空闲超时的中转被回收。
func TestSweepIdle(t *testing.T) {
	addr := fakeTerminal(t, echoTerminal)
	m := NewManager()
	m.Limits(4, 8, 10*time.Millisecond)

	r, err := m.Open(testMeta(), addr, "secret-token")
	if err != nil {
		t.Fatalf("开中转失败：%v", err)
	}
	time.Sleep(30 * time.Millisecond)
	m.Sweep()
	if _, err := m.Get("k1", r.ID); err == nil {
		t.Fatal("空闲超时的中转应被回收")
	}
	if m.Count() != 0 {
		t.Fatalf("回收后仍有余留：%d", m.Count())
	}
}

// TestListKindFiltersByType 覆盖两族中转的列表隔离与排序。
func TestListKindFiltersByType(t *testing.T) {
	addr := fakeTerminal(t, echoTerminal)
	m := NewManager()
	m.Limits(4, 8, time.Minute)

	if _, err := m.Open(testMeta(), addr, "secret-token"); err != nil {
		t.Fatalf("开超级终端中转失败：%v", err)
	}
	ncMeta := testMeta()
	ncMeta.Kind = KindNC
	ncMeta.HostID = "nc-host-1"
	if _, err := m.Open(ncMeta, addr, "secret-token"); err != nil {
		t.Fatalf("开 NC 中转失败：%v", err)
	}
	if _, err := m.Open(testMeta(), addr, "secret-token"); err != nil {
		t.Fatalf("开第二条超级终端中转失败：%v", err)
	}

	ptyList := m.ListKind("k1", KindPTY)
	if len(ptyList) != 2 {
		t.Fatalf("超级终端中转应有 2 条，实际 %d", len(ptyList))
	}
	for _, info := range ptyList {
		if info.Kind != string(KindPTY) {
			t.Fatalf("列表混入了别的类型：%+v", info)
		}
	}
	ncList := m.ListKind("k1", KindNC)
	if len(ncList) != 1 || ncList[0].HostID != "nc-host-1" {
		t.Fatalf("NC 中转列表不对：%+v", ncList)
	}

	// 列表按登记顺序倒序（新的在前）；同一秒开出的多条也要稳定。
	all := m.List("k1")
	if len(all) != 3 {
		t.Fatalf("全量列表应有 3 条，实际 %d", len(all))
	}
	if all[0].RelayID != ptyList[0].RelayID {
		t.Fatalf("全量列表与分类列表的顺序不一致：%+v", all)
	}
	if ptyList[0].RelayID == ptyList[1].RelayID {
		t.Fatal("列表出现重复项")
	}
}

// TestRingEviction 环形缓冲淘汰旧数据后游标落到最旧可用位置。
func TestRingEviction(t *testing.T) {
	b := newRingBuffer()
	big := strings.Repeat("x", maxRingBytes/2+16)
	b.Write([]byte(big))
	b.Write([]byte(big))
	data, start, end := b.Since(0)
	if start == 0 {
		t.Fatal("最旧数据应被淘汰")
	}
	if int64(len(data)) != end-start {
		t.Fatalf("返回长度与偏移不一致：%d vs %d", len(data), end-start)
	}
}
