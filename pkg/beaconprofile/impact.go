// Package beaconprofile 的变更影响分类：塑形配置改动的后果预判。
//
// 塑形配置由部署者在监听器本地配置里维护，改动只在重启后生效。每个字段的
// 变更影响必须可预判——只影响监听器侧、只对新编译的载荷生效、需要重建路由，
// 还是会让存量载荷失联。
//
// 分类判定集中在本文件，监听器启动时用它比对上次生效的快照，
// 把「存量载荷会失联」的字段名写进系统日志。
package beaconprofile

import (
	"sort"
)

// 影响分类。
const (
	// ImpactListener 是纯监听器侧字段：热应用后立即生效，存量载荷不受影响。
	ImpactListener = "listener"
	// ImpactCompile 是编译期字段：只对之后新编译的载荷生效，存量载荷不受影响。
	ImpactCompile = "compile"
	// ImpactRemount 是路由形状字段：需要重建控制面路由，但存量载荷照常命中。
	ImpactRemount = "remount"
	// ImpactWireBreak 是对称字段：变更后存量载荷失联，须显式确认。
	ImpactWireBreak = "wire_break"
)

// ImpactOrder 是分类的稳定输出顺序。
var ImpactOrder = []string{ImpactListener, ImpactCompile, ImpactRemount, ImpactWireBreak}

// Impact 是一次变更的影响分类结果：分类名 → 变更字段列表。
type Impact map[string][]string

// HasWireBreak 判断影响分类里是否含会让存量载荷失联的变更。
func (i Impact) HasWireBreak() bool { return len(i[ImpactWireBreak]) > 0 }

// Fields 返回按稳定顺序展开的全部变更字段。
func (i Impact) Fields() []string {
	var out []string
	for _, k := range ImpactOrder {
		out = append(out, i[k]...)
	}
	return out
}

// DiffClassify 对比新旧两份 profile，给出每个变更字段的影响分类。
//
// 判定口径（与 design.md D2 一致）：
//   - 不在可下发子集内的字段（TLS/RSA/beacon salt）不计入任何分类——它们既不
//     可下发，也不该在下发时被改动；
//   - 形状字段（shapes）归 remount：需要重建路由，但存量载荷照常命中；
//   - 对称字段（挂载前缀、method、信封字段名、编码、status_ok、身份头、
//     padding 上限）归 wire_break：存量载荷会失联；
//   - 其余可下发字段按「是否只影响监听器侧」分成 listener 与 compile。
//
// padding.max_bytes 无论增减都归 wire_break：变小会让旧帧剥不净，
// 变大虽不影响旧帧，但保守口径要求一次确认覆盖该字段的全部方向。
func DiffClassify(old, new Profile) Impact {
	impact := Impact{}
	add := func(class, field string) {
		impact[class] = append(impact[class], field)
	}

	// ---- 不可下发字段：直接忽略 ----
	// TLS、RSA 材料与 beacon salt 不在可下发面内，不参与分类。

	// ---- 对称字段（wire_break）----
	if old.MountPrefix != new.MountPrefix {
		add(ImpactWireBreak, "mount_prefix")
	}
	if old.Transport.Method != new.Transport.Method {
		add(ImpactWireBreak, "transport.method")
	}
	if old.Encoding != new.Encoding {
		add(ImpactWireBreak, "encoding")
	}
	if old.Response.StatusOK != new.Response.StatusOK {
		add(ImpactWireBreak, "response.status_ok")
	}
	if old.Padding.MaxBytes != new.Padding.MaxBytes {
		add(ImpactWireBreak, "padding.max_bytes")
	}
	if old.Crypto.IDHeader != new.Crypto.IDHeader {
		add(ImpactWireBreak, "crypto.id_header")
	}
	if old.Crypto.HandshakeHeader != new.Crypto.HandshakeHeader {
		add(ImpactWireBreak, "crypto.handshake_header")
	}
	if old.Envelope.RequestUserField != new.Envelope.RequestUserField {
		add(ImpactWireBreak, "envelope.request_user_field")
	}
	if old.Envelope.RequestDataField != new.Envelope.RequestDataField {
		add(ImpactWireBreak, "envelope.request_data_field")
	}
	if old.Envelope.ResponseUserField != new.Envelope.ResponseUserField {
		add(ImpactWireBreak, "envelope.response_user_field")
	}
	if old.Envelope.ResponseDataField != new.Envelope.ResponseDataField {
		add(ImpactWireBreak, "envelope.response_data_field")
	}
	if old.Envelope.MsgField != new.Envelope.MsgField {
		add(ImpactWireBreak, "envelope.msg_field")
	}
	if old.Envelope.StatusField != new.Envelope.StatusField {
		add(ImpactWireBreak, "envelope.status_field")
	}

	// ---- 形状字段（remount）----
	if !equalStrings(old.Shapes.Alive.Suffixes, new.Shapes.Alive.Suffixes) {
		add(ImpactRemount, "shapes.alive.suffixes")
	}
	if !equalStrings(old.Shapes.Heartbeat.Suffixes, new.Shapes.Heartbeat.Suffixes) {
		add(ImpactRemount, "shapes.heartbeat.suffixes")
	}
	if !equalStrings(old.Shapes.Result.Suffixes, new.Shapes.Result.Suffixes) {
		add(ImpactRemount, "shapes.result.suffixes")
	}
	if !equalStrings(old.Shapes.Process.Suffixes, new.Shapes.Process.Suffixes) {
		add(ImpactRemount, "shapes.process.suffixes")
	}
	if !equalStrings(old.Shapes.FileDir.Suffixes, new.Shapes.FileDir.Suffixes) {
		add(ImpactRemount, "shapes.file_dir.suffixes")
	}
	if old.Shapes.Heartbeat.MethodGET != new.Shapes.Heartbeat.MethodGET {
		add(ImpactRemount, "shapes.heartbeat.method_get")
	}
	if old.Shapes.Heartbeat.QueryField != new.Shapes.Heartbeat.QueryField {
		add(ImpactRemount, "shapes.heartbeat.query_field")
	}

	// ---- 监听器侧字段（listener）----
	if !equalStringMap(old.Response.Headers, new.Response.Headers) {
		add(ImpactListener, "response.headers")
	}
	if !equalStringMap(old.Response.ExtraFields, new.Response.ExtraFields) {
		add(ImpactListener, "response.extra_fields")
	}
	if old.Response.StatusError != new.Response.StatusError {
		add(ImpactListener, "response.status_error")
	}
	if old.Response.StatusInvalidSession != new.Response.StatusInvalidSession {
		add(ImpactListener, "response.status_invalid_session")
	}
	if old.Crypto.PayloadProof != new.Crypto.PayloadProof {
		add(ImpactListener, "crypto.payload_proof")
	}
	if old.Crypto.PayloadBind != new.Crypto.PayloadBind {
		add(ImpactListener, "crypto.payload_bind")
	}
	if old.Crypto.TimestampSkewSeconds != new.Crypto.TimestampSkewSeconds {
		add(ImpactListener, "crypto.timestamp_skew_seconds")
	}
	if old.Crypto.ReplayTTLSeconds != new.Crypto.ReplayTTLSeconds {
		add(ImpactListener, "crypto.replay_ttl_seconds")
	}
	if old.Crypto.PersistSession != new.Crypto.PersistSession {
		add(ImpactListener, "crypto.persist_session")
	}

	// ---- 编译期字段（compile）----
	if old.Name != new.Name {
		add(ImpactCompile, "name")
	}
	if old.Transport.UserAgent != new.Transport.UserAgent {
		add(ImpactCompile, "transport.user_agent")
	}
	if !equalStringMap(old.Transport.Headers, new.Transport.Headers) {
		add(ImpactCompile, "transport.headers")
	}
	if !equalStringMap(old.Transport.ExtraFields, new.Transport.ExtraFields) {
		add(ImpactCompile, "transport.extra_fields")
	}
	if old.Transport.ContentType != new.Transport.ContentType {
		add(ImpactCompile, "transport.content_type")
	}
	if old.Transport.TimeoutSeconds != new.Transport.TimeoutSeconds {
		add(ImpactCompile, "transport.timeout_seconds")
	}
	if old.Transport.HostHeader != new.Transport.HostHeader {
		add(ImpactCompile, "transport.host_header")
	}
	if old.Transport.Proxy != new.Transport.Proxy {
		add(ImpactCompile, "transport.proxy")
	}
	if !equalScheduler(old.Scheduler, new.Scheduler) {
		add(ImpactCompile, "scheduler")
	}

	// 输出顺序稳定，便于前端 diff 与审计比对。
	for k := range impact {
		sort.Strings(impact[k])
	}
	return impact
}

// equalStrings 比较两个字符串切片（顺序无关，用于后缀池）。
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		seen[s]--
		if seen[s] < 0 {
			return false
		}
	}
	return true
}

// equalScheduler 比较两份调度配置（含 WorkingHours 的切片字段）。
func equalScheduler(a, b Scheduler) bool {
	if a.SleepSeconds != b.SleepSeconds ||
		a.JitterPercent != b.JitterPercent ||
		a.MaxRetry != b.MaxRetry ||
		a.RetryBackoffSeconds != b.RetryBackoffSeconds ||
		a.RetryBackoffMaxSeconds != b.RetryBackoffMaxSeconds ||
		a.KillDate != b.KillDate {
		return false
	}
	if a.WorkingHours.Enabled != b.WorkingHours.Enabled ||
		a.WorkingHours.Start != b.WorkingHours.Start ||
		a.WorkingHours.End != b.WorkingHours.End ||
		a.WorkingHours.OutOfHoursSleepSeconds != b.WorkingHours.OutOfHoursSleepSeconds {
		return false
	}
	return equalInts(a.WorkingHours.Days, b.WorkingHours.Days)
}

// equalInts 比较两个整型切片（顺序无关，用于工作日集合）。
func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[int]int, len(a))
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		seen[v]--
		if seen[v] < 0 {
			return false
		}
	}
	return true
}

// equalStringMap 比较两个字符串映射。
func equalStringMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}
