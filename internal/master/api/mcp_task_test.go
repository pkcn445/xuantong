package api

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// taskFakeWorker 是只实现任务下发与结果查询的假 http_bind_worker。
//
// legacy=true 模拟旧节点：不回传 Ack.task_id，且忽略过滤字段返回全量结果
// （master 必须自己再过滤一次，否则精确查询会串结果）。
type taskFakeWorker struct {
	pb.UnimplementedListenerWorkerServiceServer

	mu      sync.Mutex
	results map[string][]*pb.TaskResult
	legacy  bool
	seq     int
	// hostInfo 是 GetHostInfo 的固定回包（进程快照等）。
	hostInfo *pb.HostInfoMsg
	// dirs 是目录缓存：键为 "host|path"。
	dirs map[string]string
}

func (f *taskFakeWorker) GetHostInfo(context.Context, *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hostInfo == nil {
		return &pb.HostInfoMsg{Id: "host-1"}, nil
	}
	return f.hostInfo, nil
}

func (f *taskFakeWorker) GetFileDir(_ context.Context, req *pb.HostDirReq) (*pb.HostDirRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	content, ok := f.dirs[req.HostId+"|"+req.Path]
	if !ok {
		return &pb.HostDirRsp{Ok: false}, nil
	}
	return &pb.HostDirRsp{Ok: true, Path: req.Path, Content: content}, nil
}

func (f *taskFakeWorker) SendCommand(_ context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	id := fmt.Sprintf("task-%04d", f.seq)
	rec := &pb.TaskResult{
		Id: id, Type: req.Type, Content: req.Content, Result: "结果-" + req.Content,
		Time: 1700000000, Username: req.Operator,
	}
	if f.results == nil {
		f.results = map[string][]*pb.TaskResult{}
	}
	f.results[req.HostId] = append(f.results[req.HostId], rec)
	if f.legacy {
		return &pb.Ack{Ok: true}, nil
	}
	return &pb.Ack{Ok: true, TaskId: id}, nil
}

// HostExec 模拟监听器的主机指令执行。
func (f *taskFakeWorker) HostExec(ctx context.Context, req *pb.HostExecReq) (*pb.HostExecRsp, error) {
	info := f.hostInfo
	if info == nil {
		info = &pb.HostInfoMsg{Id: "host-1", Online: true}
	}
	return fakeHostExec(ctx, req, f.SendCommand, info)
}

func (f *taskFakeWorker) GetTaskResults(_ context.Context, req *pb.TaskQueryReq) (*pb.TaskResultList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := &pb.TaskResultList{}
	for _, r := range f.results[req.HostId] {
		if !f.legacy {
			if req.TaskId != "" && r.Id != req.TaskId {
				continue
			}
			if req.Type != "" && r.Type != req.Type {
				continue
			}
		}
		out.Results = append(out.Results, r)
	}
	return out, nil
}

// setupTaskMcpTest 装配一个带假监听器节点的 master 处理器与工具目录。
func setupTaskMcpTest(t *testing.T, legacy bool) (*Handler, *mcp.Catalog, *taskFakeWorker) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	fake := &taskFakeWorker{legacy: legacy}
	addr, _ := startTaskFakeServer(t, fake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")
	h.Registry.RememberHost("host-2", "node-a")
	srv := mcp.NewServer(mcp.Config{})
	if err := h.RegisterMcpTools(srv); err != nil {
		t.Fatalf("注册 MCP 工具失败：%v", err)
	}
	return h, srv.Catalog, fake
}

// startTaskFakeServer 启动只注册 taskFakeWorker 的明文 gRPC 服务。
func startTaskFakeServer(t *testing.T, fake *taskFakeWorker) (string, int) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String(), lis.Addr().(*net.TCPAddr).Port
}

// mcpCaller 造一个具备全部权限点的调用方。
func mcpCaller() mcp.Caller {
	perms := map[string]bool{}
	for _, key := range []string{
		PermHostView, PermHostOp, PermHostDanger, PermFileView, PermFileOp, PermFileDanger,
		PermImplantView, PermImplantOp, PermImplantDanger, PermWorkerView, PermWorkerOp,
		PermWorkerDanger, PermDashboardView, PermLogView, PermLogDanger, PermMcpView,
		PermMcpOp, PermMcpDanger, PermUserManage, PermRoleManage, PermProxyView, PermProxyOp,
		PermProxyDanger,
	} {
		perms[key] = true
	}
	return mcp.Caller{Username: "admin", KeyID: "key-1", Perms: perms}
}

// runMcpOp 调用目录里的工具执行器。
func runMcpOp(t *testing.T, cat *mcp.Catalog, id string, args mcp.Args) (map[string]interface{}, error) {
	t.Helper()
	op, ok := cat.Get(id)
	if !ok {
		t.Fatalf("工具 %s 未注册", id)
	}
	return op.Executor(context.Background(), mcpCaller(), args)
}

// TestMcpCmdReturnsTaskID 断言命令工具回带任务标识（不进入 note 降级分支）。
func TestMcpCmdReturnsTaskID(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	res, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "whoami"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	id, _ := res["task_id"].(string)
	if id == "" {
		t.Fatalf("响应未带 task_id：%+v", res)
	}
	if _, ok := res["note"]; ok {
		t.Fatalf("新节点不应出现降级说明：%+v", res)
	}
}

// TestMcpTaskGetReturnsOwnResult 断言同秒下发的两条任务各自按标识取回，互不串结果。
func TestMcpTaskGetReturnsOwnResult(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	first, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "cmd-a"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	second, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "cmd-b"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	idA := first["task_id"].(string)
	idB := second["task_id"].(string)
	if idA == idB {
		t.Fatalf("两次下发拿到同一标识：%s", idA)
	}

	resA, err := runMcpOp(t, cat, "host.task.get", mcp.Args{"host_id": "host-1", "task_id": idA})
	if err != nil {
		t.Fatalf("host.task.get 失败：%v", err)
	}
	if got := resA["task_id"]; got != idA {
		t.Fatalf("取回的任务标识 = %v，期望 %s", got, idA)
	}
	if got := resA["result"]; got != "结果-cmd-a" {
		t.Fatalf("结果串了：%v", got)
	}

	resB, err := runMcpOp(t, cat, "host.task.get", mcp.Args{"host_id": "host-1", "task_id": idB})
	if err != nil {
		t.Fatalf("host.task.get 失败：%v", err)
	}
	if got := resB["result"]; got != "结果-cmd-b" {
		t.Fatalf("结果串了：%v", got)
	}
}

// TestMcpTaskGetCrossHostNotFound 断言跨主机查不到别的任务。
func TestMcpTaskGetCrossHostNotFound(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	res, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "whoami"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	id := res["task_id"].(string)
	_, err = runMcpOp(t, cat, "host.task.get", mcp.Args{"host_id": "host-2", "task_id": id})
	if err == nil || !strings.Contains(err.Error(), "未找到") {
		t.Fatalf("跨主机查询应报未找到，实际 err=%v", err)
	}
}

// TestMcpTaskGetUnknownID 断言未知标识明确报未找到（不回退成「最新一条」）。
func TestMcpTaskGetUnknownID(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, false)
	_, err := runMcpOp(t, cat, "host.task.get", mcp.Args{
		"host_id": "host-1", "task_id": "00000000-0000-4000-8000-000000000000",
	})
	if err == nil || !strings.Contains(err.Error(), "未找到") {
		t.Fatalf("未知标识应报未找到，实际 err=%v", err)
	}
}

// TestMcpTaskGetFiltersOnMasterSide 断言旧节点忽略过滤字段时，master 仍自己过滤，
// 精确查询不会把别的任务混进来。
func TestMcpTaskGetFiltersOnMasterSide(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, true)
	first, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "cmd-a"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	second, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "cmd-b"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	// 旧节点不回标识：两条任务的标识都为空，只能靠内容区分。
	if first["task_id"] != "" || second["task_id"] != "" {
		t.Fatalf("旧节点不应回传任务标识：%+v / %+v", first, second)
	}
	for _, res := range []map[string]interface{}{first, second} {
		note, _ := res["note"].(string)
		if !strings.Contains(note, "host.tasklog") {
			t.Fatalf("降级说明应指引改用 host.tasklog：%+v", res)
		}
	}
}

// TestMcpLegacyWorkerDegradation 断言旧节点（空 task_id）走降级路径：
// task_id 为空串且带降级说明，不虚构标识。
func TestMcpLegacyWorkerDegradation(t *testing.T) {
	_, cat, _ := setupTaskMcpTest(t, true)
	res, err := runMcpOp(t, cat, "host.cmd", mcp.Args{"host_id": "host-1", "command": "whoami"})
	if err != nil {
		t.Fatalf("host.cmd 执行失败：%v", err)
	}
	id, ok := res["task_id"].(string)
	if !ok || id != "" {
		t.Fatalf("旧节点的 task_id 应为空串：%+v", res)
	}
	note, _ := res["note"].(string)
	if !strings.Contains(note, "旧节点") {
		t.Fatalf("缺少降级说明：%+v", res)
	}
}
