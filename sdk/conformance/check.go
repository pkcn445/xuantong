package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/dynamicpb"

	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
	"xuantong/sdk/workersdk"
)

// CheckState 是单检查项的状态。
type CheckState string

const (
	// StatePass 表示通过。
	StatePass CheckState = "PASS"
	// StateDegraded 表示可选能力未实现，master 会走降级路径（不算失败）。
	StateDegraded CheckState = "DEGRADED"
	// StateFail 表示不合规。
	StateFail CheckState = "FAIL"
)

// CheckItem 是一条检查结果。
type CheckItem struct {
	Method   string     `json:"method"`
	Optional bool       `json:"optional,omitempty"`
	State    CheckState `json:"state"`
	Detail   string     `json:"detail,omitempty"`
}

// Report 是一次节点合规检查的完整结果。
type Report struct {
	ContractVersion string      `json:"contract_version"`
	Service         string      `json:"service"`
	Kind            string      `json:"kind"`
	Spec            string      `json:"spec,omitempty"`
	Name            string      `json:"name,omitempty"`
	Version         string      `json:"version,omitempty"`
	Addr            string      `json:"addr"`
	Reachable       bool        `json:"reachable"`
	Level           string      `json:"level,omitempty"`
	Items           []CheckItem `json:"items"`
	OK              bool        `json:"ok"`
	Error           string      `json:"error,omitempty"`
}

// Options 是检查选项。
type Options struct {
	// SkipAuthProbe 跳过「错误密钥必须被拒」的探测。
	SkipAuthProbe bool
	// ProbeTimeout 是单次方法探测的超时，缺省 5 秒。
	ProbeTimeout time.Duration
}

// CheckNode 对 addr 上的节点做黑盒合规检查。
//
// 检查项：错误密钥必须被拒、GetStatus 身份与 meta/capability、逐个固定方法
// 的存在性与可选方法降级。它不验证业务语义，也不修改节点状态（写方法用
// 最小无效参数探测；实现不严谨的节点可能产生副作用，建议对测试节点运行）。
func CheckNode(ctx context.Context, addr, accessKey, kind string, opts Options) (*Report, error) {
	contract, ok := LookupKind(kind)
	if !ok {
		return nil, fmt.Errorf("未知节点类别 %q", kind)
	}
	if strings.TrimSpace(addr) == "" {
		return nil, fmt.Errorf("目标地址为空")
	}
	if opts.ProbeTimeout <= 0 {
		opts.ProbeTimeout = 5 * time.Second
	}

	report := &Report{
		ContractVersion: ContractVersion,
		Service:         contract.Name,
		Kind:            kind,
		Addr:            addr,
	}

	// 1) 错误密钥必须被拒。
	if !opts.SkipAuthProbe {
		report.Items = append(report.Items, probeWrongKey(ctx, addr, accessKey, contract, opts.ProbeTimeout))
	}

	// 2) 正确密钥调用 GetStatus。
	conn, err := pbrpc.Dial(addr, accessKey)
	if err != nil {
		report.Error = "建立连接失败：" + err.Error()
		report.Items = append(report.Items, CheckItem{Method: "GetStatus", State: StateFail, Detail: report.Error})
		return report, nil
	}
	defer conn.Close()

	callCtx, cancel := context.WithTimeout(ctx, opts.ProbeTimeout)
	defer cancel()
	var st pb.WorkerStatus
	if err := conn.Invoke(callCtx, "/"+contract.Name+"/GetStatus", &pb.Empty{}, &st); err != nil {
		code := status.Code(err)
		detail := "GetStatus 调用失败：" + code.String()
		if isUnreachable(code) {
			report.Error = "节点不可达或鉴权未通过：" + code.String()
			report.Items = append(report.Items, CheckItem{Method: "GetStatus", State: StateFail, Detail: detail})
			return report, nil
		}
		report.Reachable = true
		report.Items = append(report.Items, CheckItem{Method: "GetStatus", State: StateFail, Detail: detail})
		report.OK = false
		return report, nil
	}
	report.Reachable = true
	report.Spec = st.GetSpec()
	report.Name = st.GetName()
	report.Version = st.GetVersion()

	// 3) 身份、meta_json、capability_json。
	report.Items = append(report.Items, validateStatus(contract, &st)...)

	// 4) 逐个方法探测（GetStatus 已单独验证）。
	for _, m := range contract.Methods {
		if m.Name == "GetStatus" {
			continue
		}
		report.Items = append(report.Items, probeMethod(ctx, conn, contract, m, opts.ProbeTimeout))
	}

	report.OK = true
	level := "L3"
	for _, item := range report.Items {
		if item.State == StateFail {
			report.OK = false
			level = ""
			break
		}
		if item.State == StateDegraded {
			level = "L2"
		}
	}
	report.Level = level
	return report, nil
}

// probeWrongKey 用与正确密钥等长的错误密钥调用 GetStatus，期望 UNAUTHENTICATED。
func probeWrongKey(ctx context.Context, addr, accessKey string, contract Contract, timeout time.Duration) CheckItem {
	item := CheckItem{Method: "auth"}
	wrong := strings.Repeat("0", len(accessKey))
	if len(wrong) == 0 {
		wrong = "0000000000000000"
	}
	if wrong == accessKey {
		wrong = strings.Repeat("1", len(wrong))
	}
	conn, err := pbrpc.Dial(addr, wrong)
	if err != nil {
		item.State = StateFail
		item.Detail = "建立鉴权探测连接失败"
		return item
	}
	defer conn.Close()

	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var st pb.WorkerStatus
	err = conn.Invoke(callCtx, "/"+contract.Name+"/GetStatus", &pb.Empty{}, &st)
	if err == nil {
		item.State = StateFail
		item.Detail = "错误密钥仍被放行：服务端未校验令牌或存在放行分支"
		return item
	}
	switch status.Code(err) {
	case codes.Unauthenticated:
		item.State = StatePass
		item.Detail = "错误密钥被拒（UNAUTHENTICATED）"
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled, codes.Unknown:
		item.State = StateFail
		item.Detail = "鉴权探测未能完成：" + status.Code(err).String()
	default:
		item.State = StateFail
		item.Detail = "错误密钥返回了非 UNAUTHENTICATED 的应答：" + status.Code(err).String()
	}
	return item
}

// validateStatus 校验 GetStatus 的身份、meta_json 与 capability_json。
func validateStatus(contract Contract, st *pb.WorkerStatus) []CheckItem {
	var items []CheckItem

	statusItem := CheckItem{Method: "GetStatus"}
	switch {
	case st.GetKind() != contract.Kind:
		statusItem.State = StateFail
		statusItem.Detail = fmt.Sprintf("kind=%q，期望 %q", st.GetKind(), contract.Kind)
	case strings.TrimSpace(st.GetName()) == "":
		statusItem.State = StateFail
		statusItem.Detail = "name 为空"
	case strings.TrimSpace(st.GetVersion()) == "":
		statusItem.State = StateFail
		statusItem.Detail = "version 为空"
	case ValidateSpec(contract.Kind, st.GetSpec()) != nil:
		statusItem.State = StateFail
		statusItem.Detail = ValidateSpec(contract.Kind, st.GetSpec()).Error()
	default:
		statusItem.State = StatePass
		statusItem.Detail = fmt.Sprintf("kind=%s spec=%s name=%s", st.GetKind(), st.GetSpec(), st.GetName())
	}
	items = append(items, statusItem)

	metaItem := CheckItem{Method: "meta_json"}
	if err := validateMeta(contract.Kind, st.GetSpec(), st.GetMetaJson()); err != nil {
		metaItem.State = StateFail
		metaItem.Detail = err.Error()
	} else {
		metaItem.State = StatePass
		metaItem.Detail = "公开端点字段完整"
	}
	items = append(items, metaItem)

	capItem := CheckItem{Method: "capability_json"}
	if err := validateCapability(contract.Kind, st.GetSpec(), st.GetCapabilityJson()); err != nil {
		capItem.State = StateFail
		capItem.Detail = err.Error()
	} else {
		capItem.State = StatePass
		capItem.Detail = "xt-caps/v1 清单合法且身份一致"
	}
	items = append(items, capItem)

	return items
}

// validateMeta 校验 meta_json 的家族级字段。
func validateMeta(kind, spec, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("meta_json 为空")
	}
	var meta map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return fmt.Errorf("meta_json 不是合法 JSON 对象：%w", err)
	}
	if len(meta) == 0 {
		return fmt.Errorf("meta_json 是空对象")
	}
	str := func(key string) string {
		var s string
		_ = json.Unmarshal(meta[key], &s)
		return s
	}
	features := func() map[string]bool {
		var list []string
		_ = json.Unmarshal(meta["features"], &list)
		out := make(map[string]bool, len(list))
		for _, f := range list {
			out[f] = true
		}
		return out
	}
	switch kind {
	case KindListener:
		if str("public_addr") == "" {
			return fmt.Errorf("meta_json 缺少 public_addr")
		}
		if got := str("protocol"); got != spec {
			return fmt.Errorf("meta_json.protocol=%q 与 spec=%q 不一致", got, spec)
		}
	case KindPty:
		if str("public_addr") == "" || str("route_path") == "" {
			return fmt.Errorf("meta_json 缺少 public_addr 或 route_path")
		}
		if !features()["dp_key_v1"] {
			return fmt.Errorf("meta_json.features 缺少 dp_key_v1")
		}
	case KindFile:
		for _, key := range []string{"api_addr", "public_addr_api", "public_addr_beacon"} {
			if str(key) == "" {
				return fmt.Errorf("meta_json 缺少 %s", key)
			}
		}
		var routes []string
		if err := json.Unmarshal(meta["routes"], &routes); err != nil || len(routes) != 7 {
			return fmt.Errorf("meta_json.routes 必须是 7 条字符串")
		}
		// 文件面协议 v2（统一帧 + 认证加密）是文件节点的唯一数据面形态，master 在
		// 文件投递 / 回传 / 注入链路上对主机 caps 与节点 features 双侧 fail-closed
		// 校验：缺任一特征，文件与注入类任务一律被拒。
		for _, feature := range []string{"cred_handshake_v1", "fs_proto_v2"} {
			if !features()[feature] {
				return fmt.Errorf("meta_json.features 缺少 %s", feature)
			}
		}
	case KindNc:
		if str("public_addr") == "" || str("route_path") == "" {
			return fmt.Errorf("meta_json 缺少 public_addr 或 route_path")
		}
	case KindProxy:
		for _, key := range []string{"public_addr", "route_path", "forward_bind", "forward_public_host"} {
			if str(key) == "" {
				return fmt.Errorf("meta_json 缺少 %s", key)
			}
		}
		if !features()["proxy_stream_key_v1"] {
			return fmt.Errorf("meta_json.features 缺少 proxy_stream_key_v1")
		}
	}
	return nil
}

// validateCapability 校验 capability_json 的结构与节点身份。
func validateCapability(kind, spec, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("capability_json 为空")
	}
	m, err := workersdk.ParseCapabilityManifest(raw)
	if err != nil {
		return fmt.Errorf("capability_json 不合法：%w", err)
	}
	if m.Worker.Kind != kind {
		return fmt.Errorf("capability_json.worker.kind=%q 与节点类别 %q 不一致", m.Worker.Kind, kind)
	}
	if m.Worker.Spec != spec {
		return fmt.Errorf("capability_json.worker.spec=%q 与节点 spec=%q 不一致", m.Worker.Spec, spec)
	}
	return nil
}

// probeMethod 用最小空请求探测一个方法是否存在。
func probeMethod(ctx context.Context, conn *grpc.ClientConn, contract Contract, m Method, timeout time.Duration) CheckItem {
	item := CheckItem{Method: m.Name, Optional: m.Optional}
	md := m.desc
	if md == nil {
		item.State = StateFail
		item.Detail = "缺少 proto 方法描述符"
		return item
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req := dynamicpb.NewMessage(md.Input())
	resp := dynamicpb.NewMessage(md.Output())
	fullMethod := "/" + contract.Name + "/" + m.Name

	var err error
	if !m.ClientStreaming && !m.ServerStreaming {
		err = conn.Invoke(callCtx, fullMethod, req, resp)
	} else {
		desc := &grpc.StreamDesc{
			StreamName:    m.Name,
			ClientStreams: m.ClientStreaming,
			ServerStreams: m.ServerStreaming,
		}
		var stream grpc.ClientStream
		stream, err = conn.NewStream(callCtx, desc, fullMethod)
		if err == nil {
			if sendErr := stream.SendMsg(req); sendErr != nil {
				err = sendErr
			} else if closeErr := stream.CloseSend(); closeErr != nil {
				err = closeErr
			} else {
				err = stream.RecvMsg(resp)
			}
		}
	}

	state, detail := classify(m, err)
	item.State = state
	item.Detail = detail
	return item
}

// classify 把一次方法探测的结果映射为合规状态。
func classify(m Method, err error) (CheckState, string) {
	if err == nil {
		return StatePass, "返回业务结果"
	}
	code := status.Code(err)
	switch code {
	case codes.Unimplemented:
		if m.Optional {
			return StateDegraded, "UNIMPLEMENTED（master 走降级路径）"
		}
		return StateFail, "必需方法返回 UNIMPLEMENTED"
	case codes.Unauthenticated:
		return StateFail, "UNAUTHENTICATED（鉴权未通过）"
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled, codes.Unknown, codes.Internal, codes.DataLoss:
		return StateFail, "节点故障或内部错误：" + code.String()
	default:
		return StatePass, "以 " + code.String() + " 应答（方法存在）"
	}
}

// isUnreachable 判断错误是否说明"根本没能完成一次调用"。
func isUnreachable(code codes.Code) bool {
	switch code {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled, codes.Unknown:
		return true
	}
	return false
}
