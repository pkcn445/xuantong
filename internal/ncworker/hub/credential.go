package hub

// 反弹接入凭据：nc 节点自行铸发的一次性短 TTL 凭据。
//
// 背景：反弹端口对公网开放，此前任何能连上的来源都会被无条件登记为在线主机，
// 并在操作员打开该主机的终端时收到操作员的全部击键。接入凭据把「能连上端口」
// 提升为「持有节点铸发的凭据」。
//
// 凭据形态：受害端在反弹命令里把凭据作为**首行**发出（`XVB1 <token>\n`），
// 节点在登记主机前校验并剥离该行。
//
// 凭据表只在进程内存：不落库、不进系统日志、不进任何列表响应。

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

// 接入凭据的参数。
const (
	// AccessCredentialBytes 是接入凭据的随机字节数（32 字节 = 128 位）。
	//
	// 取 128 位而非沿用操作员终端凭证的 16 位字符串：接入凭据会被操作员
	// 分发出去（贴在文档、工单、聊天记录里），熵要高。
	AccessCredentialBytes = 16

	// AccessCredentialTTL 是接入凭据的默认有效期。
	//
	// 10 分钟足够操作员把命令交给受害端并等它执行完；再长就意味着凭据
	// 泄露后的可用窗口过大。
	AccessCredentialTTL = 10 * time.Minute

	// MaxAccessCredentialTTL 是接入凭据有效期的上限。
	MaxAccessCredentialTTL = 10 * time.Minute

	// AccessCredentialTableLimit 是凭据表的容量上限。
	//
	// 防的是「反复申请凭据把内存吃光」：申请要走 gRPC（有节点接入密钥
	// 鉴权），但一个拿到节点密钥的人可以短时间申请大量凭据。
	AccessCredentialTableLimit = 256

	// accessCredentialPrefix 是凭据首行的固定前缀。
	//
	// 前缀让实现能立刻区分「这是接入凭据行」与「受害端 shell 的第一行输出」——
	// 受害端连上就开始吐 shell 提示符，若按纯 hex 解析首行会把提示符误判成
	// 凭据并吃掉（操作员打开终端时看到的是被截掉一行的 shell）。
	accessCredentialPrefix = "XVB1 "

	// accessCredentialMaxLine 是首行的字节上限。
	//
	// 凭据行是定长的（前缀 + 32 位 hex + 换行 = 38 字节）。给到 128 字节
	// 是为了让实现能容下尾部空白与将来可能的格式微调，同时挡住「发一大段
	// 数据把节点内存吃光」。
	accessCredentialMaxLine = 128

	// accessCredentialReadTimeout 是等待首行的超时。
	//
	// 受害端执行命令后立刻连过来并发送首行，正常路径上毫秒级到达。8 秒
	// 足够覆盖慢速网络与 shell 启动开销，同时让「连上不说话」的扫描器
	// 只占用 8 秒。
	accessCredentialReadTimeout = 8 * time.Second
)

// accessCredential 是一条接入凭据。
type accessCredential struct {
	// token 是凭据本体（32 位十六进制）。
	token string

	// listenPort 是该凭据绑定的反弹端口。
	//
	// 绑定端口是为了让凭据不能被用在另一个端口上：操作员可能同时开多条
	// 转发/反弹，凭据跨端口复用会让「哪条连接是授权的」变得不可判。
	listenPort int

	// subject 是用途标签（可选），仅供操作员辨识，不参与校验。
	subject string

	// expires 是到期时间。
	expires time.Time

	// createdAt 是铸发时间，用于容量超限时淘汰最早的条目。
	createdAt time.Time
}

// MintAccessCredential 在节点上铸发一条反弹接入凭据。
//
// 凭据由节点生成：master 只转发调用与结果，不持有任何生成材料。
//
// 返回的凭据是明文（调用方要交给操作员），但它只存在于内存表里——
// 节点不落库、不写日志、不在任何列表响应里回显。
func (m *Manager) MintAccessCredential(listenPort int, subject string, ttl time.Duration) (string, time.Time, error) {
	// 端口必须是本节点已配置的反弹端口。
	if !m.hasShellPort(listenPort) {
		return "", time.Time{}, errInvalidListenPort
	}
	if ttl <= 0 {
		ttl = AccessCredentialTTL
	}
	if ttl > MaxAccessCredentialTTL {
		ttl = MaxAccessCredentialTTL
	}
	raw := make([]byte, AccessCredentialBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(raw)
	now := time.Now()
	cred := &accessCredential{
		token:      token,
		listenPort: listenPort,
		subject:    subject,
		expires:    now.Add(ttl),
		createdAt:  now,
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	// 容量超限：淘汰最早创建的未过期条目。
	// 正常路径上凭据表远达不到上限（每条凭据用一次即删）。
	for len(m.accessCreds) >= AccessCredentialTableLimit {
		oldestKey := ""
		var oldest time.Time
		first := true
		for key, c := range m.accessCreds {
			if first || c.createdAt.Before(oldest) {
				oldestKey, oldest, first = key, c.createdAt, false
			}
		}
		if oldestKey == "" {
			break
		}
		delete(m.accessCreds, oldestKey)
	}
	m.accessCreds[token] = cred
	return token, cred.expires, nil
}

// ConsumeAccessCredential 校验并消费一条接入凭据。
//
// 语义：命中即消费（单次使用）。凭据不存在、已过期、已用过或端口不匹配
// 一律拒绝——四种失败对外表现一致，不透露是哪一条失败。
//
// 返回值 consumed 为 true 表示认证通过。
func (m *Manager) ConsumeAccessCredential(token string, listenPort int) bool {
	if token == "" {
		return false
	}
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()
	cred, ok := m.accessCreds[token]
	if !ok {
		return false
	}
	// 端口不匹配时**不**消费凭据：这把凭据在它自己的端口上仍然有效。
	// 攻击者拿一个端口 A 的凭据去试端口 B，不会把 A 的凭据消耗掉。
	if cred.listenPort != listenPort {
		return false
	}
	// 命中即消费（单次使用）：认证通过与否都把这把凭据摘掉。
	delete(m.accessCreds, token)
	if now.After(cred.expires) {
		return false
	}
	return true
}

// pruneAccessCredentialsLocked 清理过期凭据。
func (m *Manager) pruneAccessCredentialsLocked(now time.Time) {
	for token, cred := range m.accessCreds {
		if now.After(cred.expires) {
			delete(m.accessCreds, token)
		}
	}
}

// hasShellPort 判断端口是否属于本节点已配置的反弹端口。
func (m *Manager) hasShellPort(port int) bool {
	for _, p := range m.shellPorts {
		if p == port {
			return true
		}
	}
	return false
}

// errInvalidListenPort 表示请求的反弹端口不属于本节点。
var errInvalidListenPort = &accessCredentialError{"反弹端口不属于本节点"}

// accessCredentialError 是接入凭据相关的错误。
type accessCredentialError struct{ msg string }

func (e *accessCredentialError) Error() string { return e.msg }

// parseAccessCredentialLine 解析首行并取出凭据。
//
// 返回凭据与是否识别出凭据行。前缀不匹配时返回 ok=false——调用方据此
// 关闭连接（首行不是凭据行意味着连接方不是本平台授权的受害端）。
//
// 解析失败时一律不把首行内容写进错误信息：首行是攻击者可控的。
func parseAccessCredentialLine(line string) (string, bool) {
	trimmed := strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(trimmed, accessCredentialPrefix) {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(trimmed, accessCredentialPrefix))
	if len(token) != AccessCredentialBytes*2 {
		return "", false
	}
	// 必须是合法十六进制。
	if _, err := hex.DecodeString(token); err != nil {
		return "", false
	}
	return token, true
}
