// Package beaconprofile 定义 http_bind_worker 的可塑形控制面 profile。
//
// profile 并入 http_bind_worker.json 的顶层 "profile" 字段，不单独落文件。
// 同一份结构既用于 worker 本地配置校验，也由 builder 渲染进四棵 Beacons
// 模板树的 config/conf.go；Beacon 侧的 profile 包字段必须与这里保持一致。
package beaconprofile

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultUserAgent 是未配置时的默认 UA（不再使用 Go 默认的 Go-http-client/1.1）。
const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

// Profile 是控制面线上形态与调度配置的完整集合。
type Profile struct {
	Name        string    `json:"name"`
	MountPrefix string    `json:"mount_prefix"`
	Transport   Transport `json:"transport"`
	Envelope    Envelope  `json:"envelope"`
	Encoding    string    `json:"encoding"`
	Padding     Padding   `json:"padding"`
	Response    Response  `json:"response"`
	TLS         TLS       `json:"tls"`
	Crypto      Crypto    `json:"crypto"`
	Scheduler   Scheduler `json:"scheduler"`
	Shapes      Shapes    `json:"shapes"`

	// present 标记 profile 是否来自配置/默认值；用于区分“未配置”与显式零值。
	present bool
}

// Transport 是请求侧形态。
type Transport struct {
	Method         string            `json:"method"`
	UserAgent      string            `json:"user_agent"`
	Headers        map[string]string `json:"headers"`
	ContentType    string            `json:"content_type"`
	TimeoutSeconds int               `json:"timeout_seconds"`
	HostHeader     string            `json:"host_header"`
	Proxy          Proxy             `json:"proxy"`

	// ExtraFields 是请求体伪装字段：后门合成进请求 JSON，编译期固化。
	// 监听器按字段名解析既有信封字段，忽略这些伪装字段。
	ExtraFields map[string]string `json:"extra_fields"`
}

// Proxy 是控制面与 fileworker 数据面共用的代理配置。
type Proxy struct {
	Mode string `json:"mode"` // none / system / manual
	URL  string `json:"url"`
}

// Envelope 是请求/响应信封的 JSON 字段名。
type Envelope struct {
	RequestUserField  string `json:"request_user_field"`
	RequestDataField  string `json:"request_data_field"`
	ResponseUserField string `json:"response_user_field"`
	ResponseDataField string `json:"response_data_field"`
	MsgField          string `json:"msg_field"`
	StatusField       string `json:"status_field"`
}

// Padding 是加密前随机填充的最大字节数。
type Padding struct {
	MaxBytes int `json:"max_bytes"`
}

// Response 是响应状态码与静态响应头。
type Response struct {
	Headers              map[string]string `json:"headers"`
	StatusOK             int               `json:"status_ok"`
	StatusError          int               `json:"status_error"`
	StatusInvalidSession int               `json:"status_invalid_session"`

	// ExtraFields 是响应体伪装字段：监听器合并进信封响应，存量后门按字段名解析不受影响。
	ExtraFields map[string]string `json:"extra_fields"`
}

// Shapes 是各控制面路由的形状化配置。
//
// 形状只影响**新编译载荷**的请求形态；监听器侧对每条路由同时挂载 exact 与
// 通配路径，存量无后缀载荷照常命中。
type Shapes struct {
	Alive     RouteShape     `json:"alive"`
	Heartbeat HeartbeatShape `json:"heartbeat"`
	Result    RouteShape     `json:"result"`
	Process   RouteShape     `json:"process"`
	FileDir   RouteShape     `json:"file_dir"`
}

// RouteShape 是单条控制面路由的形状。
type RouteShape struct {
	// Suffixes 是 URI 后缀池：后门每次请求随机选一个追加在路由值之后，
	// 流量外形像取静态资源。空表示不加后缀。
	Suffixes []string `json:"suffixes"`
}

// HeartbeatShape 是心跳路由（控制面下标 1）的形状。
type HeartbeatShape struct {
	// Suffixes 是心跳路由的 URI 后缀池；语义同 RouteShape.Suffixes。
	Suffixes []string `json:"suffixes"`

	// MethodGET 为真时心跳改用 GET，上行密封数据放 query 参数。
	// 密封后超过 GETQueryLimit 字节时后门自动回落 POST。
	MethodGET bool `json:"method_get"`

	// QueryField 是承载上行密封数据的 query 参数名；缺省 "q"。
	QueryField string `json:"query_field"`
}

// GETQueryLimit 是 GET 形态心跳上行数据的字节上限（含编码后长度）；超过即回落 POST。
const GETQueryLimit = 1500

// DefaultQueryField 是心跳 GET 形态下 query 参数的缺省名。
const DefaultQueryField = "q"

// 后缀池的约束：单条长度上限与每池条数上限。
const (
	MaxSuffixLength = 64
	MaxSuffixCount  = 8
)

// TLS 是原生 HTTPS 配置。
//
// 证书与 pin 属节点本地材料：可下发面会整段剔除 TLS（见 PushableRedact），
// 因此这些字段带 omitempty——空值不出现在下发 JSON 里。
type TLS struct {
	Enabled    bool   `json:"enabled"`
	CertFile   string `json:"cert_file,omitempty"`
	KeyFile    string `json:"key_file,omitempty"`
	PinSHA256  string `json:"pin_sha256,omitempty"`
	ServerName string `json:"server_name,omitempty"`
}

// Crypto 是握手与载荷加密配置。
//
// RSA 私钥路径、位数与 beacon salt 是节点本地身份材料：可下发面会剔除它们，
// 因此这些字段带 omitempty——空值不出现在下发 JSON 里。
type Crypto struct {
	RSAKeyFile           string `json:"rsa_key_file,omitempty"`
	RSABits              int    `json:"rsa_bits,omitempty"`
	BeaconSalt           string `json:"beacon_salt,omitempty"`
	IDHeader             string `json:"id_header"`
	HandshakeHeader      string `json:"handshake_header"`
	TimestampSkewSeconds int    `json:"timestamp_skew_seconds"`
	ReplayTTLSeconds     int    `json:"replay_ttl_seconds"`
	PersistSession       bool   `json:"persist_session"`

	// PayloadProof 是载荷证明的校验模式：
	//   required（缺省）——握手必须带有效载荷证明，否则拒绝；
	//   optional——接受无证明的旧握手并写告警日志（供存量载荷重编译期间过渡）。
	//
	// 只在监听器侧生效，不渲染进后门配置。
	PayloadProof string `json:"payload_proof"`

	// PayloadBind 是载荷与主机身份的绑定策略：
	//   loose（缺省）——同一载荷可对应多个主机标识，绑定只作记录；
	//   strict——同一载荷同时只允许一个主机标识，换标识的握手一律拒绝。
	//
	// 只在监听器侧生效，不渲染进后门配置。
	PayloadBind string `json:"payload_bind"`
}

// 载荷证明模式与绑定策略的取值。
const (
	// PayloadProofRequired 要求握手必须带有效载荷证明（缺省）。
	PayloadProofRequired = "required"
	// PayloadProofOptional 接受无证明的旧握手（过渡期）。
	PayloadProofOptional = "optional"
	// PayloadBindLoose 允许同一载荷对应多个主机标识（缺省）。
	PayloadBindLoose = "loose"
	// PayloadBindStrict 同一载荷同时只允许一个主机标识。
	PayloadBindStrict = "strict"
)

// Scheduler 是编译期调度配置。
type Scheduler struct {
	SleepSeconds           int          `json:"sleep_seconds"`
	JitterPercent          int          `json:"jitter_percent"`
	MaxRetry               int          `json:"max_retry"`
	RetryBackoffSeconds    int          `json:"retry_backoff_seconds"`
	RetryBackoffMaxSeconds int          `json:"retry_backoff_max_seconds"`
	KillDate               string       `json:"kill_date"`
	WorkingHours           WorkingHours `json:"working_hours"`
}

// WorkingHours 是工作时间窗口。
type WorkingHours struct {
	Enabled                bool   `json:"enabled"`
	Start                  string `json:"start"`
	End                    string `json:"end"`
	Days                   []int  `json:"days"` // 0=周日 ... 6=周六
	OutOfHoursSleepSeconds int    `json:"out_of_hours_sleep_seconds"`
}

// Default 返回一份完整的默认 profile。
func Default() Profile {
	p := Profile{
		Name:        "default",
		MountPrefix: "/api/v1",
		Transport: Transport{
			Method:         "POST",
			UserAgent:      DefaultUserAgent,
			Headers:        map[string]string{},
			ContentType:    "application/json",
			TimeoutSeconds: 30,
			Proxy:          Proxy{Mode: "none"},
			ExtraFields:    map[string]string{},
		},
		Envelope: Envelope{
			RequestUserField:  "username",
			RequestDataField:  "image",
			ResponseUserField: "username",
			ResponseDataField: "image",
			MsgField:          "msg",
			StatusField:       "status",
		},
		Encoding: "base64",
		Padding:  Padding{MaxBytes: 0},
		Response: Response{
			Headers:              map[string]string{},
			StatusOK:             200,
			StatusError:          400,
			StatusInvalidSession: 401,
			ExtraFields:          map[string]string{},
		},
		TLS: TLS{Enabled: false},
		Crypto: Crypto{
			RSABits:              2048,
			IDHeader:             "X-Beacon-Id",
			HandshakeHeader:      "X-Beacon-Handshake",
			TimestampSkewSeconds: 300,
			ReplayTTLSeconds:     600,
			PersistSession:       true,
			PayloadProof:         PayloadProofRequired,
			PayloadBind:          PayloadBindLoose,
		},
		Scheduler: Scheduler{
			SleepSeconds:           10,
			JitterPercent:          20,
			MaxRetry:               5,
			RetryBackoffSeconds:    5,
			RetryBackoffMaxSeconds: 300,
			WorkingHours: WorkingHours{
				Enabled:                false,
				Start:                  "09:00",
				End:                    "18:00",
				Days:                   []int{1, 2, 3, 4, 5},
				OutOfHoursSleepSeconds: 300,
			},
		},
		Shapes: Shapes{
			Alive:     RouteShape{Suffixes: []string{}},
			Result:    RouteShape{Suffixes: []string{}},
			Process:   RouteShape{Suffixes: []string{}},
			FileDir:   RouteShape{Suffixes: []string{}},
			Heartbeat: HeartbeatShape{Suffixes: []string{}, QueryField: DefaultQueryField},
		},
		present: true,
	}
	return p
}

// UnmarshalJSON 先铺默认值再解码，保证缺省字段有值、显式零值（如 jitter=0）不被覆盖。
func (p *Profile) UnmarshalJSON(data []byte) error {
	d := Default()
	type alias Profile
	if err := json.Unmarshal(data, (*alias)(&d)); err != nil {
		return err
	}
	d.present = true
	*p = d
	return nil
}

// Present 返回 profile 是否已从配置或默认值初始化。
func (p Profile) Present() bool { return p.present }

// MarkPresent 标记 profile 已初始化（测试或程序化构造时使用）。
func (p *Profile) MarkPresent() { p.present = true }

// ApplyDefaults 为未初始化的 profile 铺默认值；已初始化时保留显式零值。
func (p *Profile) ApplyDefaults() {
	if !p.present {
		*p = Default()
		return
	}
	d := Default()
	if p.Name == "" {
		p.Name = d.Name
	}
	if p.MountPrefix == "" {
		p.MountPrefix = d.MountPrefix
	}
	if p.Transport.Method == "" {
		p.Transport.Method = d.Transport.Method
	}
	if p.Transport.UserAgent == "" {
		p.Transport.UserAgent = d.Transport.UserAgent
	}
	if p.Transport.ContentType == "" {
		p.Transport.ContentType = d.Transport.ContentType
	}
	if p.Transport.TimeoutSeconds == 0 {
		p.Transport.TimeoutSeconds = d.Transport.TimeoutSeconds
	}
	if p.Transport.Proxy.Mode == "" {
		p.Transport.Proxy.Mode = d.Transport.Proxy.Mode
	}
	if p.Envelope.RequestUserField == "" {
		p.Envelope.RequestUserField = d.Envelope.RequestUserField
	}
	if p.Envelope.RequestDataField == "" {
		p.Envelope.RequestDataField = d.Envelope.RequestDataField
	}
	if p.Envelope.ResponseUserField == "" {
		p.Envelope.ResponseUserField = d.Envelope.ResponseUserField
	}
	if p.Envelope.ResponseDataField == "" {
		p.Envelope.ResponseDataField = d.Envelope.ResponseDataField
	}
	if p.Envelope.MsgField == "" {
		p.Envelope.MsgField = d.Envelope.MsgField
	}
	if p.Envelope.StatusField == "" {
		p.Envelope.StatusField = d.Envelope.StatusField
	}
	if p.Encoding == "" {
		p.Encoding = d.Encoding
	}
	if p.Response.StatusOK == 0 {
		p.Response.StatusOK = d.Response.StatusOK
	}
	if p.Response.StatusError == 0 {
		p.Response.StatusError = d.Response.StatusError
	}
	if p.Response.StatusInvalidSession == 0 {
		p.Response.StatusInvalidSession = d.Response.StatusInvalidSession
	}
	if p.Crypto.RSABits == 0 {
		p.Crypto.RSABits = d.Crypto.RSABits
	}
	if p.Crypto.IDHeader == "" {
		p.Crypto.IDHeader = d.Crypto.IDHeader
	}
	if p.Crypto.HandshakeHeader == "" {
		p.Crypto.HandshakeHeader = d.Crypto.HandshakeHeader
	}
	if p.Crypto.TimestampSkewSeconds == 0 {
		p.Crypto.TimestampSkewSeconds = d.Crypto.TimestampSkewSeconds
	}
	if p.Crypto.ReplayTTLSeconds == 0 {
		p.Crypto.ReplayTTLSeconds = d.Crypto.ReplayTTLSeconds
	}
	if p.Crypto.PayloadProof == "" {
		p.Crypto.PayloadProof = d.Crypto.PayloadProof
	}
	if p.Crypto.PayloadBind == "" {
		p.Crypto.PayloadBind = d.Crypto.PayloadBind
	}
	if p.Scheduler.SleepSeconds == 0 {
		p.Scheduler.SleepSeconds = d.Scheduler.SleepSeconds
	}
	// jitter_percent 允许显式 0，不能按零值补默认。
	if p.Scheduler.RetryBackoffSeconds == 0 {
		p.Scheduler.RetryBackoffSeconds = d.Scheduler.RetryBackoffSeconds
	}
	if p.Scheduler.RetryBackoffMaxSeconds == 0 {
		p.Scheduler.RetryBackoffMaxSeconds = d.Scheduler.RetryBackoffMaxSeconds
	}
	if p.Scheduler.WorkingHours.Start == "" {
		p.Scheduler.WorkingHours.Start = d.Scheduler.WorkingHours.Start
	}
	if p.Scheduler.WorkingHours.End == "" {
		p.Scheduler.WorkingHours.End = d.Scheduler.WorkingHours.End
	}
	if p.Scheduler.WorkingHours.Days == nil {
		p.Scheduler.WorkingHours.Days = append([]int(nil), d.Scheduler.WorkingHours.Days...)
	}
	if p.Scheduler.WorkingHours.OutOfHoursSleepSeconds == 0 {
		p.Scheduler.WorkingHours.OutOfHoursSleepSeconds = d.Scheduler.WorkingHours.OutOfHoursSleepSeconds
	}
	if p.Transport.Headers == nil {
		p.Transport.Headers = map[string]string{}
	}
	if p.Response.Headers == nil {
		p.Response.Headers = map[string]string{}
	}
	if p.Transport.ExtraFields == nil {
		p.Transport.ExtraFields = map[string]string{}
	}
	if p.Response.ExtraFields == nil {
		p.Response.ExtraFields = map[string]string{}
	}
	p.Shapes.Alive.Suffixes = defaultSuffixes(p.Shapes.Alive.Suffixes)
	p.Shapes.Result.Suffixes = defaultSuffixes(p.Shapes.Result.Suffixes)
	p.Shapes.Process.Suffixes = defaultSuffixes(p.Shapes.Process.Suffixes)
	p.Shapes.FileDir.Suffixes = defaultSuffixes(p.Shapes.FileDir.Suffixes)
	p.Shapes.Heartbeat.Suffixes = defaultSuffixes(p.Shapes.Heartbeat.Suffixes)
	if p.Shapes.Heartbeat.QueryField == "" {
		p.Shapes.Heartbeat.QueryField = DefaultQueryField
	}
	p.present = true
}

// trimSuffixes 去空白并返回新切片。
//
// 不能就地改写元素：profile 的副本共享底层数组，就地改写会与并发读该配置的
// 请求处理打架（竞态检测会报）。返回新切片让规范化只作用于副本自身。
func trimSuffixes(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.TrimSpace(s)
	}
	return out
}

// defaultSuffixes 把空后缀池规整为空切片（避免 nil 与空切片在比较时表现不同）。
func defaultSuffixes(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// Normalize 规范化可接受的输入（去空白、校验前缀形状前的整理）。
func (p *Profile) Normalize() {
	p.Name = strings.TrimSpace(p.Name)
	p.MountPrefix = strings.TrimSpace(p.MountPrefix)
	p.Transport.Method = strings.ToUpper(strings.TrimSpace(p.Transport.Method))
	p.Transport.UserAgent = strings.TrimSpace(p.Transport.UserAgent)
	p.Transport.ContentType = strings.TrimSpace(p.Transport.ContentType)
	p.Transport.HostHeader = strings.TrimSpace(p.Transport.HostHeader)
	p.TLS.ServerName = strings.TrimSpace(p.TLS.ServerName)
	p.Crypto.IDHeader = strings.TrimSpace(p.Crypto.IDHeader)
	p.Crypto.HandshakeHeader = strings.TrimSpace(p.Crypto.HandshakeHeader)
	p.Crypto.BeaconSalt = strings.TrimSpace(p.Crypto.BeaconSalt)
	p.Crypto.RSAKeyFile = strings.TrimSpace(p.Crypto.RSAKeyFile)
	p.Crypto.PayloadProof = strings.ToLower(strings.TrimSpace(p.Crypto.PayloadProof))
	p.Crypto.PayloadBind = strings.ToLower(strings.TrimSpace(p.Crypto.PayloadBind))
	if p.Encoding != "" {
		p.Encoding = strings.ToLower(strings.TrimSpace(p.Encoding))
	}
	if p.Transport.Proxy.Mode != "" {
		p.Transport.Proxy.Mode = strings.ToLower(strings.TrimSpace(p.Transport.Proxy.Mode))
	}
	p.Shapes.Heartbeat.QueryField = strings.TrimSpace(p.Shapes.Heartbeat.QueryField)
	p.Shapes.Alive.Suffixes = trimSuffixes(p.Shapes.Alive.Suffixes)
	p.Shapes.Heartbeat.Suffixes = trimSuffixes(p.Shapes.Heartbeat.Suffixes)
	p.Shapes.Result.Suffixes = trimSuffixes(p.Shapes.Result.Suffixes)
	p.Shapes.Process.Suffixes = trimSuffixes(p.Shapes.Process.Suffixes)
	p.Shapes.FileDir.Suffixes = trimSuffixes(p.Shapes.FileDir.Suffixes)
	if p.MountPrefix != "" && p.MountPrefix != "/" && !strings.HasPrefix(p.MountPrefix, "/") {
		p.MountPrefix = "/" + p.MountPrefix
	}
	if p.MountPrefix != "" && p.MountPrefix != "/" {
		p.MountPrefix = strings.TrimRight(p.MountPrefix, "/")
	}
	if p.MountPrefix == "" {
		// 空串按未配置处理；根路径显式写 "/"。
		p.MountPrefix = "/api/v1"
	}
}

// MountPath 返回 Gin 挂载前缀；根路径返回空串。
func (p Profile) MountPath() string {
	if p.MountPrefix == "/" {
		return ""
	}
	return p.MountPrefix
}

// Encode 按 profile 编码输出。
func (p Profile) Encode(data []byte) string {
	switch p.Encoding {
	case "hex":
		return hex.EncodeToString(data)
	case "base64url":
		return base64.RawURLEncoding.EncodeToString(data)
	default:
		return base64.StdEncoding.EncodeToString(data)
	}
}

// Decode 解析 profile 编码。
func (p Profile) Decode(s string) ([]byte, error) {
	switch p.Encoding {
	case "hex":
		return hex.DecodeString(s)
	case "base64url":
		return base64.RawURLEncoding.DecodeString(s)
	default:
		return base64.StdEncoding.DecodeString(s)
	}
}

// Scheme 返回控制面 scheme（TLS 开关决定）。
func (p Profile) Scheme() string {
	if p.TLS.Enabled {
		return "https"
	}
	return "http"
}

// Validate 校验 profile；返回错误说明第一处不合法项。
func (p Profile) Validate() error {
	if p.Name == "" {
		return fmt.Errorf("profile.name 不能为空")
	}
	if p.MountPrefix != "" && p.MountPrefix != "/" {
		if !strings.HasPrefix(p.MountPrefix, "/") {
			return fmt.Errorf("profile.mount_prefix 必须以 / 开头")
		}
		if strings.ContainsAny(p.MountPrefix, " \t\r\n?#") {
			return fmt.Errorf("profile.mount_prefix 含非法字符")
		}
		if strings.HasSuffix(p.MountPrefix, "/") {
			return fmt.Errorf("profile.mount_prefix 不能以 / 结尾")
		}
	}
	switch p.Transport.Method {
	case "POST", "PUT":
	default:
		return fmt.Errorf("profile.transport.method 仅支持 POST/PUT，当前 %q", p.Transport.Method)
	}
	if err := validateHeaderValue("user_agent", p.Transport.UserAgent); err != nil {
		return err
	}
	if err := validateHeaderValue("content_type", p.Transport.ContentType); err != nil {
		return err
	}
	if err := validateHeaderValue("host_header", p.Transport.HostHeader); err != nil {
		return err
	}
	if p.Transport.HostHeader != "" && strings.ContainsAny(p.Transport.HostHeader, " \t/") {
		return fmt.Errorf("profile.transport.host_header 只能是主机名[:端口]")
	}
	for name, value := range p.Transport.Headers {
		if err := validateHeaderName(name); err != nil {
			return err
		}
		if err := validateHeaderValue(name, value); err != nil {
			return err
		}
	}
	for name, value := range p.Response.Headers {
		if err := validateHeaderName(name); err != nil {
			return fmt.Errorf("response.headers: %w", err)
		}
		if err := validateHeaderValue(name, value); err != nil {
			return fmt.Errorf("response.headers: %w", err)
		}
	}
	if err := validateExtraFields("transport.extra_fields", p.Transport.ExtraFields, p.Envelope); err != nil {
		return err
	}
	if err := validateExtraFields("response.extra_fields", p.Response.ExtraFields, p.Envelope); err != nil {
		return err
	}
	if p.Transport.TimeoutSeconds < 1 || p.Transport.TimeoutSeconds > 600 {
		return fmt.Errorf("profile.transport.timeout_seconds 必须在 1–600 之间")
	}
	switch p.Transport.Proxy.Mode {
	case "none", "system", "manual":
	default:
		return fmt.Errorf("profile.transport.proxy.mode 必须是 none/system/manual")
	}
	if p.Transport.Proxy.Mode == "manual" {
		u, err := url.Parse(p.Transport.Proxy.URL)
		if err != nil || u.Host == "" {
			return fmt.Errorf("profile.transport.proxy.url 不是合法 URL")
		}
		switch u.Scheme {
		case "http", "https", "socks5":
		default:
			return fmt.Errorf("profile.transport.proxy.url 仅支持 http/https/socks5")
		}
	}
	if err := validateEnvelope(p.Envelope); err != nil {
		return err
	}
	switch p.Encoding {
	case "base64", "base64url", "hex":
	default:
		return fmt.Errorf("profile.encoding 必须是 base64/base64url/hex")
	}
	if p.Padding.MaxBytes < 0 || p.Padding.MaxBytes > 4096 {
		return fmt.Errorf("profile.padding.max_bytes 必须在 0–4096 之间")
	}
	for name, code := range map[string]int{
		"status_ok": p.Response.StatusOK, "status_error": p.Response.StatusError,
		"status_invalid_session": p.Response.StatusInvalidSession,
	} {
		if code < 100 || code > 599 {
			return fmt.Errorf("profile.response.%s 必须在 100–599 之间", name)
		}
	}
	if p.Response.StatusOK < 200 || p.Response.StatusOK > 299 || p.Response.StatusOK == 204 || p.Response.StatusOK == 205 {
		return fmt.Errorf("profile.response.status_ok 必须是可携带响应体的 2xx")
	}
	if p.TLS.CertFile != "" || p.TLS.KeyFile != "" {
		if p.TLS.CertFile == "" || p.TLS.KeyFile == "" {
			return fmt.Errorf("profile.tls.cert_file 与 key_file 必须同时配置")
		}
	}
	if p.TLS.ServerName != "" && (strings.Contains(p.TLS.ServerName, "/") || strings.Contains(p.TLS.ServerName, "://")) {
		return fmt.Errorf("profile.tls.server_name 只能是主机名")
	}
	if err := validateHeaderValue("server_name", p.TLS.ServerName); err != nil {
		return err
	}
	if p.TLS.PinSHA256 != "" {
		if _, err := ParsePin(p.TLS.PinSHA256); err != nil {
			return fmt.Errorf("profile.tls.pin_sha256: %w", err)
		}
	}
	if p.Crypto.BeaconSalt != "" {
		if len(p.Crypto.BeaconSalt) != 32 {
			return fmt.Errorf("profile.crypto.beacon_salt 必须是 32 位十六进制")
		}
		for _, r := range p.Crypto.BeaconSalt {
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return fmt.Errorf("profile.crypto.beacon_salt 含非十六进制字符")
			}
		}
	}
	switch p.Crypto.RSABits {
	case 2048, 3072, 4096:
	default:
		return fmt.Errorf("profile.crypto.rsa_bits 仅支持 2048/3072/4096")
	}
	if err := validateHeaderName(p.Crypto.IDHeader); err != nil {
		return fmt.Errorf("profile.crypto.id_header: %w", err)
	}
	if err := validateHeaderName(p.Crypto.HandshakeHeader); err != nil {
		return fmt.Errorf("profile.crypto.handshake_header: %w", err)
	}
	if strings.EqualFold(p.Crypto.IDHeader, p.Crypto.HandshakeHeader) {
		return fmt.Errorf("profile.crypto.id_header 与 handshake_header 不能相同")
	}
	if p.Crypto.TimestampSkewSeconds < 30 || p.Crypto.TimestampSkewSeconds > 3600 {
		return fmt.Errorf("profile.crypto.timestamp_skew_seconds 必须在 30–3600 之间")
	}
	if p.Crypto.ReplayTTLSeconds < p.Crypto.TimestampSkewSeconds || p.Crypto.ReplayTTLSeconds > 86400 {
		return fmt.Errorf("profile.crypto.replay_ttl_seconds 必须 >= skew 且 <= 86400")
	}
	switch p.Crypto.PayloadProof {
	case PayloadProofRequired, PayloadProofOptional:
	default:
		return fmt.Errorf("profile.crypto.payload_proof 必须是 required/optional，当前 %q", p.Crypto.PayloadProof)
	}
	switch p.Crypto.PayloadBind {
	case PayloadBindLoose, PayloadBindStrict:
	default:
		return fmt.Errorf("profile.crypto.payload_bind 必须是 loose/strict，当前 %q", p.Crypto.PayloadBind)
	}
	if p.Scheduler.SleepSeconds < 1 || p.Scheduler.SleepSeconds > 86400 {
		return fmt.Errorf("profile.scheduler.sleep_seconds 必须在 1–86400 之间")
	}
	if p.Scheduler.JitterPercent < 0 || p.Scheduler.JitterPercent > 90 {
		return fmt.Errorf("profile.scheduler.jitter_percent 必须在 0–90 之间")
	}
	if p.Scheduler.MaxRetry < 0 || p.Scheduler.MaxRetry > 20 {
		return fmt.Errorf("profile.scheduler.max_retry 必须在 0–20 之间")
	}
	if p.Scheduler.RetryBackoffSeconds < 1 || p.Scheduler.RetryBackoffSeconds > 3600 {
		return fmt.Errorf("profile.scheduler.retry_backoff_seconds 必须在 1–3600 之间")
	}
	if p.Scheduler.RetryBackoffMaxSeconds < p.Scheduler.RetryBackoffSeconds || p.Scheduler.RetryBackoffMaxSeconds > 86400 {
		return fmt.Errorf("profile.scheduler.retry_backoff_max_seconds 必须 >= 基础 backoff 且 <= 86400")
	}
	if p.Scheduler.KillDate != "" {
		if _, err := ParseKillDate(p.Scheduler.KillDate); err != nil {
			return err
		}
	}
	if err := validateWorkingHours(p.Scheduler.WorkingHours); err != nil {
		return err
	}
	return p.validateShapes()
}

// validateShapes 校验路由形状：后缀池字符集与规模、心跳 GET 的 query 字段名。
func (p Profile) validateShapes() error {
	pools := map[string][]string{
		"shapes.alive.suffixes":     p.Shapes.Alive.Suffixes,
		"shapes.heartbeat.suffixes": p.Shapes.Heartbeat.Suffixes,
		"shapes.result.suffixes":    p.Shapes.Result.Suffixes,
		"shapes.process.suffixes":   p.Shapes.Process.Suffixes,
		"shapes.file_dir.suffixes":  p.Shapes.FileDir.Suffixes,
	}
	for name, pool := range pools {
		if err := validateSuffixPool(name, pool); err != nil {
			return err
		}
	}
	if p.Shapes.Heartbeat.QueryField == "" {
		return fmt.Errorf("profile.shapes.heartbeat.query_field 不能为空")
	}
	if strings.ContainsAny(p.Shapes.Heartbeat.QueryField, " \t\r\n\"'{}[]:,") {
		return fmt.Errorf("profile.shapes.heartbeat.query_field 含非法字符")
	}
	return nil
}

// validateSuffixPool 校验单个后缀池：条数上限、单条长度、字符集与禁止路径穿越。
func validateSuffixPool(name string, pool []string) error {
	if len(pool) > MaxSuffixCount {
		return fmt.Errorf("profile.%s 条数超限：%d（上限 %d）", name, len(pool), MaxSuffixCount)
	}
	for _, s := range pool {
		if s == "" {
			return fmt.Errorf("profile.%s 含空后缀", name)
		}
		if len(s) > MaxSuffixLength {
			return fmt.Errorf("profile.%s 后缀过长（%d 字符，上限 %d）", name, len(s), MaxSuffixLength)
		}
		for _, r := range s {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			case r == '.', r == '_', r == '~', r == '-', r == '/':
			default:
				return fmt.Errorf("profile.%s 后缀 %q 含非法字符", name, s)
			}
		}
		if strings.Contains(s, "..") {
			return fmt.Errorf("profile.%s 后缀 %q 不允许包含 ..", name, s)
		}
		if strings.HasPrefix(s, "/") || strings.HasSuffix(s, "/") {
			return fmt.Errorf("profile.%s 后缀 %q 不能以 / 开头或结尾", name, s)
		}
	}
	return nil
}

// validateExtraFields 校验伪装字段：字段名合法、值禁 CR/LF，且不与信封字段名冲突。
func validateExtraFields(name string, fields map[string]string, e Envelope) error {
	envelopeFields := map[string]bool{
		e.RequestUserField:  true,
		e.RequestDataField:  true,
		e.ResponseUserField: true,
		e.ResponseDataField: true,
		e.MsgField:          true,
		e.StatusField:       true,
	}
	for field, value := range fields {
		if err := validateHeaderName(field); err != nil {
			return fmt.Errorf("profile.%s: %w", name, err)
		}
		if err := validateHeaderValue(field, value); err != nil {
			return fmt.Errorf("profile.%s: %w", name, err)
		}
		if envelopeFields[field] {
			return fmt.Errorf("profile.%s 字段 %q 与信封字段名冲突", name, field)
		}
	}
	return nil
}

func validateEnvelope(e Envelope) error {
	fields := map[string]string{
		"request_user_field": e.RequestUserField, "request_data_field": e.RequestDataField,
		"response_user_field": e.ResponseUserField, "response_data_field": e.ResponseDataField,
		"msg_field": e.MsgField, "status_field": e.StatusField,
	}
	for name, value := range fields {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("profile.envelope.%s 不能为空", name)
		}
		if strings.ContainsAny(value, " \t\r\n\"'{}[]:,") {
			return fmt.Errorf("profile.envelope.%s 含非法字符", name)
		}
	}
	if e.RequestUserField == e.RequestDataField {
		return fmt.Errorf("profile.envelope 请求字段不能相同")
	}
	if e.ResponseUserField == e.ResponseDataField {
		return fmt.Errorf("profile.envelope 响应字段不能相同")
	}
	return nil
}

func validateWorkingHours(w WorkingHours) error {
	if !w.Enabled {
		return nil
	}
	if _, _, err := ParseHourMinute(w.Start); err != nil {
		return fmt.Errorf("profile.scheduler.working_hours.start: %w", err)
	}
	if _, _, err := ParseHourMinute(w.End); err != nil {
		return fmt.Errorf("profile.scheduler.working_hours.end: %w", err)
	}
	if w.Start == w.End {
		return fmt.Errorf("profile.scheduler.working_hours 起止时间不能相同")
	}
	seen := map[int]bool{}
	for _, d := range w.Days {
		if d < 0 || d > 6 {
			return fmt.Errorf("profile.scheduler.working_hours.days 必须在 0–6 之间")
		}
		if seen[d] {
			return fmt.Errorf("profile.scheduler.working_hours.days 含重复值")
		}
		seen[d] = true
	}
	if w.OutOfHoursSleepSeconds < 30 || w.OutOfHoursSleepSeconds > 86400 {
		return fmt.Errorf("profile.scheduler.working_hours.out_of_hours_sleep_seconds 必须在 30–86400 之间")
	}
	return nil
}

func validateHeaderName(name string) error {
	if name == "" {
		return fmt.Errorf("header 名不能为空")
	}
	for _, r := range name {
		if r <= 32 || r >= 127 || strings.ContainsRune("()<>@,;:\\\"/[]?={}", r) {
			return fmt.Errorf("header 名 %q 非法", name)
		}
	}
	return nil
}

func validateHeaderValue(name, value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("%s 含 CR/LF", name)
	}
	return nil
}

// ParseKillDate 解析 YYYY-MM-DD（本地日期零点）或 RFC3339。
func ParseKillDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("profile.scheduler.kill_date 必须是 YYYY-MM-DD 或 RFC3339")
}

// ParseHourMinute 解析 HH:MM 为分钟数。
func ParseHourMinute(s string) (int, int, error) {
	parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("时间必须是 HH:MM")
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("小时非法")
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, fmt.Errorf("分钟非法")
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("时间超出范围")
	}
	return h, m, nil
}

// ParsePin 解析 64 位十六进制 SPKI pin。
func ParsePin(s string) ([]byte, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if len(s) != 64 {
		return nil, fmt.Errorf("pin 必须是 64 位十六进制")
	}
	out := make([]byte, 32)
	for i := 0; i < 32; i++ {
		v, err := strconv.ParseUint(s[i*2:i*2+2], 16, 8)
		if err != nil {
			return nil, fmt.Errorf("pin 含非十六进制字符")
		}
		out[i] = byte(v)
	}
	return out, nil
}
