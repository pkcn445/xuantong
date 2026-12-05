package hub

import (
	"bufio"
	"errors"
	"io"
	"net"
)

// 接入认证的失败原因。
//
// 这些原因只用于节点内部的判定与日志，**不返回给连接方**——
// 连接方只看到连接被关闭。日志里也只记来源 IP 与笼统原因，
// 不记首行内容（首行是攻击者可控的）。
var (
	// errIngressTimeout 表示等待首行超时。
	errIngressTimeout = errors.New("等待接入凭据首行超时")

	// errIngressNoCredential 表示首行不是凭据行。
	errIngressNoCredential = errors.New("首行不是接入凭据")

	// errIngressInvalidCredential 表示凭据格式非法。
	errIngressInvalidCredential = errors.New("接入凭据格式非法")

	// errIngressCredentialRejected 表示凭据不存在、已过期或已用过。
	errIngressCredentialRejected = errors.New("接入凭据无效")
)

// authenticateIngress 读取并校验反弹连接的首行凭据。
//
// 流程：读首行（≤128 字节）→ 解析 → 校验并消费凭据。
//
// 校验通过时首行已被读走，**不会**进入后续的字节流——凭据因此不会出现在
// 操作员终端的回显缓冲里，也不会被写进节点日志。
//
// 返回 false 表示认证失败，调用方必须关闭连接且不得登记任何主机记录。
//
// 读超时由调用方在连接上设置（bufio.Reader 不暴露底层连接）。
func (m *Manager) authenticateIngress(reader *bufio.Reader, listenPort int, remoteIP string) bool {
	token, err := readAccessCredentialLine(reader)
	if err != nil {
		m.logIngressFailure(remoteIP, err)
		return false
	}
	if !m.ConsumeAccessCredential(token, listenPort) {
		m.logIngressFailure(remoteIP, errIngressCredentialRejected)
		return false
	}
	return true
}

// readAccessCredentialLine 读取首行并解析出凭据。
//
// 首行长度上限 accessCredentialMaxLine：受害端的凭据行是定长的
// （前缀 + 32 位 hex + 换行），给到 128 字节既能容下尾部空白，
// 又能挡住「发一大段数据把节点内存吃光」。
func readAccessCredentialLine(reader *bufio.Reader) (string, error) {
	line, err := readLimitedLine(reader, accessCredentialMaxLine)
	if err != nil {
		if errors.Is(err, errLineTooLong) {
			return "", errIngressInvalidCredential
		}
		// 超时与连接中断都归为「拿不到凭据」。
		if isTimeout(err) {
			return "", errIngressTimeout
		}
		return "", errIngressNoCredential
	}
	token, ok := parseAccessCredentialLine(line)
	if !ok {
		return "", errIngressNoCredential
	}
	return token, nil
}

// errLineTooLong 表示首行超出长度上限。
var errLineTooLong = errors.New("首行过长")

// readLimitedLine 读一行（以 \n 结尾），超过 limit 字节即报错。
//
// 自己实现而不用 bufio.Reader.ReadString：ReadString 会把整行读进内存，
// 攻击者发一兆字节不带换行就能让节点分配一兆内存。ReadSlice 在超长时
// 返回 ErrBufferFull 并保留已读片段——这里据此判定为「过长」并停止。
func readLimitedLine(reader *bufio.Reader, limit int) (string, error) {
	var buf []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		if err == nil {
			buf = append(buf, chunk...)
			if len(buf) > limit {
				return "", errLineTooLong
			}
			return string(buf), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			buf = append(buf, chunk...)
			if len(buf) > limit {
				return "", errLineTooLong
			}
			// 缓冲被填满但还没见到换行：继续读，超过上限即放弃。
			continue
		}
		if len(buf) > 0 && errors.Is(err, io.EOF) {
			// 连接在换行前关闭：把已读部分当作一行处理。
			return string(buf), nil
		}
		return "", err
	}
}

// isTimeout 判断错误是否为网络超时。
func isTimeout(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) {
		return ne.Timeout()
	}
	return false
}

// logIngressFailure 记录一次接入认证失败。
//
// 只记来源 IP 与笼统原因，不记首行内容、不记凭据——两者都是攻击者可控或
// 敏感的。日志用于让操作员看见「有人在扫反弹端口」。
func (m *Manager) logIngressFailure(remoteIP string, err error) {
	m.log("nc 主机", "接入认证失败：来源 "+remoteIP+"："+err.Error())
}
