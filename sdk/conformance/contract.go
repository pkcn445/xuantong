// Package conformance 实现 SDK 的固定 RPC 契约校验。
//
// 契约的唯一机读来源是 proto 服务描述符：Contracts 按类别返回五套服务的
// 方法表（名称、请求/应答、流式、可选标记），CheckServer 校验一个已注册的
// gRPC 服务端是否与契约逐项一致，CheckNode 则对外部节点做黑盒探测。
//
// 本包不定义任何方法名字符串常量表——方法名一律从 proto 描述符读取，
// 避免 SDK 与 proto 各维护一份而漂移。
package conformance

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "xuantong/sdk/proto"
)

// ContractVersion 是本 SDK 实现的固定 RPC 契约版本。
const ContractVersion = "xt-worker-contract/v1"

// ManifestSchema 是机读契约清单的格式标识。
const ManifestSchema = "xt-rpc-manifest/v1"

// KindListener 等是五类节点的台账类别标识。
const (
	KindListener = "listener"
	KindPty      = "pty"
	KindFile     = "file"
	KindNc       = "nc"
	KindProxy    = "proxy"
)

// ListenerService 是监听器服务的完整 gRPC 服务名。
const ListenerService = "vb.ListenerWorkerService"

// ServiceName 返回某类别节点实现的服务全名。
func ServiceName(kind string) (string, bool) {
	switch kind {
	case KindListener:
		return ListenerService, true
	case KindPty:
		return "vb.PtyWorkerService", true
	case KindFile:
		return "vb.FileWorkerService", true
	case KindNc:
		return "vb.NcWorkerService", true
	case KindProxy:
		return "vb.ProxyWorkerService", true
	}
	return "", false
}

// Method 是一个固定 RPC 方法的契约描述。
type Method struct {
	// Name 是方法名（不含服务前缀）。
	Name string
	// Input / Output 是消息的全名（如 vb.Empty）。
	Input  string
	Output string
	// ClientStreaming / ServerStreaming 标记流式方向。
	ClientStreaming bool
	ServerStreaming bool
	// Optional 为 true 表示节点允许返回 UNIMPLEMENTED，master 有降级路径。
	Optional bool

	desc protoreflect.MethodDescriptor
}

// Contract 是一套固定服务的契约。
type Contract struct {
	// Name 是完整 gRPC 服务名（如 vb.ListenerWorkerService）。
	Name string
	// Kind 是节点类别（listener/pty/file/nc/proxy）。
	Kind string
	// Spec 是固定规范标识；监听器为 "*"，表示由节点声明协议标识。
	Spec string
	// Methods 按 proto 定义顺序排列。
	Methods []Method
}

// OptionalMethods 返回该服务允许回 UNIMPLEMENTED 的方法名（按方法表顺序）。
func (c Contract) OptionalMethods() []string {
	out := make([]string, 0, 4)
	for _, m := range c.Methods {
		if m.Optional {
			out = append(out, m.Name)
		}
	}
	return out
}

// Method 按名称查找方法。
func (c Contract) Method(name string) (Method, bool) {
	for _, m := range c.Methods {
		if m.Name == name {
			return m, true
		}
	}
	return Method{}, false
}

// RequiredMethods 返回必需方法名。
func (c Contract) RequiredMethods() []string {
	out := make([]string, 0, len(c.Methods))
	for _, m := range c.Methods {
		if !m.Optional {
			out = append(out, m.Name)
		}
	}
	return out
}

// contractSpecs 是五套服务的静态元数据。方法表不在这里，来自 proto 描述符。
var contractSpecs = []struct {
	name     string
	kind     string
	spec     string
	file     protoreflect.FileDescriptor
	service  protoreflect.Name
	optional []string
}{
	{
		name: ListenerService, kind: KindListener, spec: "*",
		file: pb.File_listenerworker_proto, service: "ListenerWorkerService",
		optional: []string{"ListHostsPaged", "GetBuilderMenu", "GeneratePayload", "ConsoleExec", "CreateLateralLink", "RevokeLateralLink", "ListLateralLinks", "GetLateralTask", "HostExec"},
	},
	{
		name: "vb.PtyWorkerService", kind: KindPty, spec: "pty/v1",
		file: pb.File_ptyworker_proto, service: "PtyWorkerService",
	},
	{
		name: "vb.FileWorkerService", kind: KindFile, spec: "file/v1",
		file: pb.File_fileworker_proto, service: "FileWorkerService",
		optional: []string{"GrantCurlUpload", "ListCurlUploads", "RevokeCurlUpload", "PutCredential", "ListCredentials", "GetCredential", "DelCredential"},
	},
	{
		name: "vb.NcWorkerService", kind: KindNc, spec: "nc/v1",
		file: pb.File_ncworker_proto, service: "NcWorkerService",
		optional: []string{"ReleaseOperatorSession", "CreateAccessCredential"},
	},
	{
		name: "vb.ProxyWorkerService", kind: KindProxy, spec: "proxy/v1",
		file: pb.File_proxyworker_proto, service: "ProxyWorkerService",
		optional: []string{"GetClientKey", "ProbePort", "ProbeForwardTarget", "CreateUpstreamLink", "ListUpstreamLinks", "RemoveUpstreamLink"},
	},
}

// Contracts 返回五套固定服务的契约（按监听器、终端、文件、NC、代理顺序）。
func Contracts() []Contract {
	out := make([]Contract, 0, len(contractSpecs))
	for _, spec := range contractSpecs {
		out = append(out, buildContract(spec.file, spec.service, spec.name, spec.kind, spec.spec, spec.optional))
	}
	return out
}

// buildContract 从 proto 服务描述符构造契约。
func buildContract(file protoreflect.FileDescriptor, service protoreflect.Name, name, kind, spec string, optional []string) Contract {
	optionalSet := make(map[string]bool, len(optional))
	for _, m := range optional {
		optionalSet[m] = true
	}
	c := Contract{Name: name, Kind: kind, Spec: spec}
	if file == nil {
		return c
	}
	sd := file.Services().ByName(service)
	if sd == nil {
		return c
	}
	methods := sd.Methods()
	for i := 0; i < methods.Len(); i++ {
		m := methods.Get(i)
		c.Methods = append(c.Methods, Method{
			Name:            string(m.Name()),
			Input:           string(m.Input().FullName()),
			Output:          string(m.Output().FullName()),
			ClientStreaming: m.IsStreamingClient(),
			ServerStreaming: m.IsStreamingServer(),
			Optional:        optionalSet[string(m.Name())],
			desc:            m,
		})
	}
	return c
}

// Lookup 按完整服务名或短服务名查找契约。
func Lookup(service string) (Contract, bool) {
	service = strings.TrimSpace(service)
	if service == "" {
		return Contract{}, false
	}
	if !strings.Contains(service, ".") {
		service = "vb." + service
	}
	for _, c := range Contracts() {
		if c.Name == service {
			return c, true
		}
	}
	return Contract{}, false
}

// LookupKind 按节点类别查找契约。
func LookupKind(kind string) (Contract, bool) {
	for _, c := range Contracts() {
		if c.Kind == kind {
			return c, true
		}
	}
	return Contract{}, false
}

// ValidateSpec 校验节点的规范标识是否合法。
//
// 监听器允许任意 <协议名>/v<主版本>；其余四类必须等于固定值。
func ValidateSpec(kind, spec string) error {
	c, ok := LookupKind(kind)
	if !ok {
		return fmt.Errorf("未知节点类别 %q", kind)
	}
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return fmt.Errorf("规范标识为空")
	}
	if c.Spec != "*" {
		if spec != c.Spec {
			return fmt.Errorf("%s 节点的规范标识必须是 %q，实际为 %q", kind, c.Spec, spec)
		}
		return nil
	}
	if !listenerProtocolPattern.MatchString(spec) {
		return fmt.Errorf("监听器协议标识 %q 不合法：须形如 <协议名>/v<主版本>（如 tcp/v1、dns/v1）", spec)
	}
	return nil
}

// listenerProtocolPattern 与 listenerworker.ValidateProtocol 保持同一形状。
// 这里重新声明是为了让 conformance 不依赖具体 SDK 包，避免循环导入。
var listenerProtocolPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}/v[0-9]{1,3}$`)

// ---------------------------------------------------------------------------
// 机读清单
// ---------------------------------------------------------------------------

// Manifest 是 spec/rpc-manifest.json 的结构。
type Manifest struct {
	Schema          string          `json:"schema"`
	ContractVersion string          `json:"contract_version"`
	ProtoPackage    string          `json:"proto_package"`
	Services        []ManifestEntry `json:"services"`
}

// ManifestEntry 是一套服务的清单条目。
type ManifestEntry struct {
	Name    string           `json:"name"`
	Kind    string           `json:"kind"`
	Spec    string           `json:"spec"`
	Methods []ManifestMethod `json:"methods"`
}

// ManifestMethod 是单个方法的清单条目。
type ManifestMethod struct {
	Name            string `json:"name"`
	Input           string `json:"input"`
	Output          string `json:"output"`
	ClientStreaming bool   `json:"client_streaming,omitempty"`
	ServerStreaming bool   `json:"server_streaming,omitempty"`
	Optional        bool   `json:"optional,omitempty"`
}

// BuildManifest 从 proto 描述符构造机读清单。
func BuildManifest() Manifest {
	m := Manifest{
		Schema:          ManifestSchema,
		ContractVersion: ContractVersion,
		ProtoPackage:    "vb",
	}
	for _, c := range Contracts() {
		entry := ManifestEntry{Name: c.Name, Kind: c.Kind, Spec: c.Spec}
		for _, method := range c.Methods {
			entry.Methods = append(entry.Methods, ManifestMethod{
				Name:            method.Name,
				Input:           method.Input,
				Output:          method.Output,
				ClientStreaming: method.ClientStreaming,
				ServerStreaming: method.ServerStreaming,
				Optional:        method.Optional,
			})
		}
		m.Services = append(m.Services, entry)
	}
	return m
}

// FindService 在清单中查找服务。
func (m Manifest) FindService(name string) (ManifestEntry, bool) {
	for _, s := range m.Services {
		if s.Name == name || "vb."+name == s.Name {
			return s, true
		}
	}
	return ManifestEntry{}, false
}

// SortedServiceNames 返回清单中的服务名（稳定排序，便于报告）。
func (m Manifest) SortedServiceNames() []string {
	names := make([]string, 0, len(m.Services))
	for _, s := range m.Services {
		names = append(names, s.Name)
	}
	sort.Strings(names)
	return names
}

// ---------------------------------------------------------------------------
// 服务端方法集校验
// ---------------------------------------------------------------------------

// CheckServer 校验一个 gRPC 服务端：所有已注册的已知服务都必须与 proto 契约
// 逐项一致（方法名、流式方向），且至少注册了一个已知服务。
//
// 未知服务（例如使用方额外注册的 reflection 或自定义服务）不参与判定。
func CheckServer(srv *grpc.Server) error {
	if srv == nil {
		return fmt.Errorf("gRPC 服务端为空")
	}
	info := srv.GetServiceInfo()
	checked := 0
	for _, c := range Contracts() {
		si, ok := info[c.Name]
		if !ok {
			continue
		}
		if err := checkServiceInfo(c, si); err != nil {
			return err
		}
		checked++
	}
	if checked == 0 {
		return fmt.Errorf("没有注册任何已知 worker 服务（期望 listener/pty/file/nc/proxy 之一）")
	}
	return nil
}

// CheckServerService 校验一个指定的已知服务是否已注册且方法集正确。
func CheckServerService(srv *grpc.Server, service string) error {
	if srv == nil {
		return fmt.Errorf("gRPC 服务端为空")
	}
	c, ok := Lookup(service)
	if !ok {
		return fmt.Errorf("未知服务 %q", service)
	}
	info := srv.GetServiceInfo()
	si, ok := info[c.Name]
	if !ok {
		return fmt.Errorf("服务 %s 未注册", c.Name)
	}
	return checkServiceInfo(c, si)
}

// checkServiceInfo 对比契约与 gRPC 实际注册的方法集。
func checkServiceInfo(c Contract, si grpc.ServiceInfo) error {
	actual := make(map[string]grpc.MethodInfo, len(si.Methods))
	for _, m := range si.Methods {
		actual[m.Name] = m
	}
	expected := make(map[string]bool, len(c.Methods))
	var missing []string
	for _, m := range c.Methods {
		expected[m.Name] = true
		got, ok := actual[m.Name]
		if !ok {
			missing = append(missing, m.Name)
			continue
		}
		if got.IsClientStream != m.ClientStreaming || got.IsServerStream != m.ServerStreaming {
			return fmt.Errorf("%s.%s 的流式方向与 proto 不一致（实际 client=%v server=%v，期望 client=%v server=%v）",
				c.Name, m.Name, got.IsClientStream, got.IsServerStream, m.ClientStreaming, m.ServerStreaming)
		}
	}
	var extra []string
	for name := range actual {
		if !expected[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		var parts []string
		if len(missing) > 0 {
			parts = append(parts, "缺少方法："+strings.Join(missing, ", "))
		}
		if len(extra) > 0 {
			parts = append(parts, "未在 proto 中定义的方法："+strings.Join(extra, ", "))
		}
		return fmt.Errorf("%s 的服务方法集与固定 RPC 契约不一致（%s）", c.Name, strings.Join(parts, "；"))
	}
	return nil
}
