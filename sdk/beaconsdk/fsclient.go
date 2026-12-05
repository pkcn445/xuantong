package beaconsdk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// FSClient 是文件面（文件节点数据面）的最小客户端：**只实现 HTTP 传输**。
//
// 线上行为与内置后门的 HTTP 路径帧级一致：凭据握手（一次性凭据加密 hello 首
// 帧，节点签发一次性会话密钥）→ 拉取（get/chunk/end）或推送（open/chunk/end），
// 每个包一次 POST，会话标识放 X-VB-Session 请求头。WebSocket 传输的帧格式与
// 本客户端完全相同，只是承载从 HTTP 换成 WebSocket 消息——第三方可按
// sdk/spec/beacon-development.md 的帧规范自行实现，或等待后续版本补齐。
//
// 全部参数由调用方传入（任务内容段、编译期配置或你自己的约定），本客户端不
// 读取任何配置文件；一次性凭据只作为握手首帧的加密密钥使用，MUST NOT 出现在
// URL、请求头、请求体明文或错误信息里。
type FSClient struct {
	endpoint  string
	hc        *http.Client
	sessionID string
	key       []byte
	// total 是握手应答回带的对象总长度（拉取方向；推送方向为 0）。
	total int64
}

// NewFSClient 建立到文件节点数据面的 HTTP 客户端。addr 是任务内容里的数据面
// 地址（host:port），route 是拉取 / 推送路由（0xA5/0xA6 走编译期所选传输对应
// 的路由；0xA3/0xB4 走任务第 2 段给出的 HTTP 拉取路由）。
func NewFSClient(addr, route string) *FSClient {
	return &FSClient{
		endpoint: "http://" + addr + "/api/v1" + route,
		hc:       &http.Client{Timeout: 60 * time.Second},
	}
}

// Handshake 完成凭据握手：以一次性凭据加密握手首帧，换取会话标识与会话密钥。
//
// 凭据由文件节点铸造、单次使用，握手即消费；握手应答同样以凭据加密（此刻会
// 话密钥还没确立）。op 取 FSOpPull（拉取）或 FSOpPush（推送）。
func (c *FSClient) Handshake(credential, op string) error {
	key, ok := FSKey(credential)
	if !ok {
		return errors.New("凭据格式非法")
	}
	hello, err := NewHelloFrame(credential, op)
	if err != nil {
		return err
	}
	pkt, err := EncodeFrame(hello, nil, key, FSAAD(FSRequest, ""), SealV3Raw)
	if err != nil {
		return fmt.Errorf("加密握手帧失败：%w", err)
	}
	raw, err := c.roundTrip(pkt, "")
	if err != nil {
		return fmt.Errorf("文件节点握手失败：%w", err)
	}
	ack, _, err := DecodeFrame(raw, key, FSAAD(FSResponse, ""), OpenV3Raw)
	if err != nil {
		// 握手被拒时节点只能明文回报原因（它没有可用的加密密钥）。
		if reason := plainErrorMessage(raw); reason != "" {
			return errors.New(reason)
		}
		return fmt.Errorf("握手应答解密失败：%w", err)
	}
	if ack.Error != "" {
		return errors.New(ack.Error)
	}
	if ack.Session == "" || ack.Key == "" {
		return errors.New("握手应答缺少会话信息")
	}
	skey, err := hex.DecodeString(ack.Key)
	if err != nil || len(skey) != 16 {
		return errors.New("会话密钥非法")
	}
	c.sessionID = ack.Session
	c.key = skey
	c.total = ack.Total
	return nil
}

// TotalSize 返回握手应答回带的对象总长度（拉取方向）。
func (c *FSClient) TotalSize() int64 { return c.total }

// PullObject 按帧内偏移把对象分片写入 dest（偏移幂等：同偏移重写同一片结果一致）。
func (c *FSClient) PullObject(dest io.WriterAt, total int64) error {
	return c.pullStream(total, func(offset int64, data []byte) error {
		if _, err := dest.WriteAt(data, offset); err != nil {
			return fmt.Errorf("写入落地文件失败：%w", err)
		}
		return nil
	})
}

// PullVerifiedHex 拉取 hex 文本对象、校验摘要并解码为二进制（0xA3 / 0xB4 的
// 取件口径）：对原始 hex 文本做 SHA-256 与 wantSha 比对，通过才解码。
// maxBinary 是解码后二进制的上限（防超大载荷撑爆内存）。
func (c *FSClient) PullVerifiedHex(wantSha string, maxBinary int64) ([]byte, error) {
	totalHex := c.total
	var out bytes.Buffer
	var carry byte
	haveCarry := false
	hasher := sha256.New()
	received := int64(0)
	err := c.pullStream(totalHex, func(offset int64, data []byte) error {
		hasher.Write(data)
		received += int64(len(data))
		if int64(out.Len())+int64(len(data))/2 > maxBinary {
			return errors.New("载荷超过上限")
		}
		return appendHex(&out, data, &carry, &haveCarry)
	})
	if err != nil {
		return nil, err
	}
	if haveCarry {
		return nil, errors.New("hex 长度不是偶数")
	}
	if totalHex > 0 && received != totalHex {
		return nil, errors.New("hex 长度不一致")
	}
	if wantSha == "" || !strings.EqualFold(hex.EncodeToString(hasher.Sum(nil)), wantSha) {
		return nil, errors.New("载荷摘要不匹配")
	}
	return out.Bytes(), nil
}

// PushObject 把 src 的内容推到文件节点，返回最终落盘的对象 key。
func (c *FSClient) PushObject(src io.Reader, size int64, name, extra string) (string, error) {
	reply, _, err := c.exchange(&FSFrame{Type: FSFrameOpen, Name: name, Extra: extra, Total: size}, nil)
	if err != nil {
		return "", err
	}
	if reply.Type != FSFrameOpenOK {
		return "", fmt.Errorf("文件节点拒绝打开传输：%s", reply.Type)
	}
	objectKey := reply.ObjectKey

	buf := make([]byte, FSHTTPChunkSize)
	var offset int64
	for offset < size {
		n, rerr := readChunk(src, buf)
		if n > 0 {
			chunk := buf[:n]
			reply, _, err = c.exchange(&FSFrame{
				Type:   FSFrameChunk,
				Seq:    offset / int64(FSHTTPChunkSize),
				Offset: offset,
				Length: int64(n),
				Total:  size,
			}, chunk)
			if err != nil {
				return "", err
			}
			if reply.Type != FSFrameChunkOK {
				return "", fmt.Errorf("文件节点拒绝分片：%s", reply.Type)
			}
			offset += int64(n)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", fmt.Errorf("读取待推送文件失败：%w", rerr)
		}
	}
	reply, _, err = c.exchange(&FSFrame{Type: FSFrameEnd, Total: offset}, nil)
	if err != nil {
		return "", err
	}
	if reply.Type != FSFrameEndOK {
		return "", fmt.Errorf("文件节点拒绝结束传输：%s", reply.Type)
	}
	if reply.ObjectKey != "" {
		objectKey = reply.ObjectKey
	}
	return objectKey, nil
}

// Close 释放客户端资源（HTTP 形态无长连接，会话由节点按 TTL 回收）。
func (c *FSClient) Close() error { return nil }

// exchange 发一帧并读回应答帧。
func (c *FSClient) exchange(f *FSFrame, data []byte) (*FSFrame, []byte, error) {
	pkt, err := EncodeFrame(f, data, c.key, FSAAD(FSRequest, c.sessionID), SealV3Raw)
	if err != nil {
		return nil, nil, fmt.Errorf("封装请求帧失败：%w", err)
	}
	raw, err := c.roundTrip(pkt, c.sessionID)
	if err != nil {
		return nil, nil, err
	}
	reply, payload, err := DecodeFrame(raw, c.key, FSAAD(FSResponse, c.sessionID), OpenV3Raw)
	if err != nil {
		return nil, nil, fmt.Errorf("解密应答帧失败：%w", err)
	}
	if reply.Type == FSFrameErr {
		return nil, nil, fmt.Errorf("文件节点拒绝：%s", reply.Error)
	}
	return reply, payload, nil
}

// roundTrip 发一个包并读回一个包：会话标识放 X-VB-Session 请求头（公开标识，
// 不是秘密）。错误信息只含状态码，不含端点以外的任何凭据材料。
func (c *FSClient) roundTrip(pkt []byte, sessionID string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodPost, c.endpoint, bytes.NewReader(pkt))
	if err != nil {
		return nil, fmt.Errorf("创建请求失败：%w", err)
	}
	if sessionID != "" {
		req.Header.Set(SessionHeader, sessionID)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP 请求失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("文件节点拒绝：HTTP %d %s", resp.StatusCode, plainErrorMessage(mustReadLimited(resp.Body)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, FSHTTPFrameLimit))
	if err != nil {
		return nil, fmt.Errorf("读取应答失败：%w", err)
	}
	if len(raw) == 0 {
		return nil, errors.New("文件节点返回空应答")
	}
	return raw, nil
}

// pullStream 按帧内偏移把对象分片交给回调处理；分片按请求顺序到达。
func (c *FSClient) pullStream(total int64, onChunk func(offset int64, data []byte) error) error {
	var offset int64
	for offset < total {
		reply, data, err := c.exchange(&FSFrame{Type: FSFrameGet, Offset: offset, Total: total}, nil)
		if err != nil {
			return err
		}
		switch reply.Type {
		case FSFrameChunk:
			if len(data) == 0 {
				return errors.New("文件节点返回空分片")
			}
			if err := onChunk(offset, data); err != nil {
				return err
			}
			offset += int64(len(data))
		case FSFrameEnd:
			return nil
		default:
			return fmt.Errorf("文件节点返回意外帧：%s", reply.Type)
		}
	}
	return nil
}

// readChunk 读满一个分片；文件末尾返回 (n>0, io.EOF) 或 (0, io.EOF)。
func readChunk(r io.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// appendHex 流式解码 hex，跨分片保留奇数半字节；忽略空白。
func appendHex(out *bytes.Buffer, src []byte, carry *byte, haveCarry *bool) error {
	for _, ch := range src {
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			continue
		}
		v := hexValue(ch)
		if v < 0 {
			return errors.New("非法 hex 字符")
		}
		if *haveCarry {
			out.WriteByte((*carry << 4) | byte(v))
			*haveCarry = false
		} else {
			*carry = byte(v)
			*haveCarry = true
		}
	}
	return nil
}

func hexValue(ch byte) int {
	switch {
	case ch >= '0' && ch <= '9':
		return int(ch - '0')
	case ch >= 'a' && ch <= 'f':
		return int(ch-'a') + 10
	case ch >= 'A' && ch <= 'F':
		return int(ch-'A') + 10
	}
	return -1
}

// plainErrorMessage 从明文错误回包里取出可读原因（没有则为空串）。
//
// 文件节点在无法确定凭据时没有可用的加密密钥，只能明文回
// {"code":"400","message":"..."}；把它带出来，调用方才知道是凭据无效还是
// 分区不开放。
func plainErrorMessage(raw []byte) string {
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &e); err != nil || e.Message == "" {
		return ""
	}
	return e.Message
}

// mustReadLimited 读取一小段应答体用于错误信息（有长度上限，读失败给空串）。
func mustReadLimited(r io.Reader) []byte {
	b, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return nil
	}
	return b
}
