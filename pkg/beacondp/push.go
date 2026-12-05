package beacondp

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"xuantong/pkg/crypto"
)

// PushOptions 是一次推送的参数。
type PushOptions struct {
	// Addr 是文件节点数据面对外地址（如 1.2.3.4:27003）。
	Addr string
	// Route 是数据面推送路由（/<前缀>/<uuid> 形式，取自文件节点的 meta_json）。
	Route string
	// Credential 是一次性推送凭据（32 位十六进制，由文件节点铸造）。
	Credential string
	// Filename 是展示文件名。
	Filename string
	// Data 是待推送的内容。
	Data []byte
	// Extra 是元数据附加字段（产物：operator|arch|payload_salt）。
	Extra string
	// Timeout 是本次推送的整体超时；<=0 取 5 分钟。
	Timeout time.Duration
}

// Push 用一次性凭据把内容推到文件节点数据面，返回服务端最终落盘的对象 key。
//
// 凭据在握手通过时即被文件节点消费——本函数返回后凭据即失效，重放必然失败。
// 字节流直连文件节点，不经过任何中间进程。
//
// 流程与被控端回传文件完全同构（同一套帧协议）：
//
//	hello → helloack → open → openok → chunk* → chunkok* → end → endok
func Push(ctx context.Context, opts PushOptions) (string, error) {
	if opts.Addr == "" {
		return "", fmt.Errorf("文件节点数据面地址为空")
	}
	if opts.Route == "" {
		return "", fmt.Errorf("文件节点推送路由为空")
	}
	key, ok := FSKey(opts.Credential)
	if !ok {
		return "", fmt.Errorf("推送凭据格式非法")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := &http.Client{Timeout: timeout}
	sess := &pushSession{
		client:   client,
		endpoint: pushEndpoint(opts.Addr, opts.Route),
		credKey:  key,
	}
	if err := sess.handshake(opts.Credential, FSOpPush); err != nil {
		return "", err
	}
	if _, _, err := sess.exchange(&FSFrame{
		Type:  FSFrameOpen,
		Name:  opts.Filename,
		Extra: opts.Extra,
		Total: int64(len(opts.Data)),
	}, nil); err != nil {
		return "", err
	}
	var offset int64
	for offset < int64(len(opts.Data)) {
		end := offset + int64(FSHTTPChunkSize)
		if end > int64(len(opts.Data)) {
			end = int64(len(opts.Data))
		}
		chunk := opts.Data[offset:end]
		if _, _, err := sess.exchange(&FSFrame{
			Type:   FSFrameChunk,
			Seq:    offset / int64(FSHTTPChunkSize),
			Offset: offset,
			Length: int64(len(chunk)),
			Total:  int64(len(opts.Data)),
		}, chunk); err != nil {
			return "", err
		}
		offset = end
	}
	reply, _, err := sess.exchange(&FSFrame{Type: FSFrameEnd, Total: int64(len(opts.Data))}, nil)
	if err != nil {
		return "", err
	}
	if reply.ObjectKey == "" {
		return "", fmt.Errorf("文件节点未回带落盘对象 key")
	}
	return reply.ObjectKey, nil
}

// DataPlanePrefix 是文件节点数据面的固定挂载前缀。
//
// 与后门侧一致：数据面地址一律是 <节点地址>/api/v1<路由>（历史协议沿用）。
const DataPlanePrefix = "/api/v1"

// pushEndpoint 拼出数据面推送地址。
//
// 数据面地址是 host:port，路由是 /<前缀>/<uuid>；跨机部署时地址可能带 scheme。
func pushEndpoint(addr, route string) string {
	addr = strings.TrimSpace(addr)
	if !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
		addr = "http://" + addr
	}
	return strings.TrimRight(addr, "/") + DataPlanePrefix + "/" + strings.TrimLeft(route, "/")
}

// pushSession 是一次推送的客户端会话：握手换来的会话密钥与会话标识。
type pushSession struct {
	client    *http.Client
	endpoint  string
	credKey   []byte
	sessionID string
	key       []byte
}

// handshake 完成凭据握手，换取会话标识与会话密钥。
func (s *pushSession) handshake(credential, op string) error {
	hello, err := NewHelloFrame(credential, op)
	if err != nil {
		return err
	}
	pkt, err := EncodeFrame(hello, nil, s.credKey, FSAAD(FSRequest, ""), crypto.SealV3Raw)
	if err != nil {
		return fmt.Errorf("握手首帧加密失败：%w", err)
	}
	raw, err := s.post(pkt, "")
	if err != nil {
		return fmt.Errorf("推送握手失败：%w", err)
	}
	// 应答以凭据加密：此时会话密钥还没确立，附加认证数据里不含会话标识。
	ack, _, err := DecodeFrame(raw, s.credKey, FSAAD(FSResponse, ""), crypto.OpenV3Raw)
	if err != nil {
		return fmt.Errorf("推送握手应答解密失败：%w", err)
	}
	if ack.Error != "" {
		return fmt.Errorf("推送握手失败：%s", ack.Error)
	}
	if ack.Session == "" || ack.Key == "" {
		return fmt.Errorf("推送握手应答缺少会话信息")
	}
	rawKey, err := hex.DecodeString(ack.Key)
	if err != nil || len(rawKey) != 16 {
		return fmt.Errorf("推送握手应答的会话密钥非法")
	}
	s.sessionID = ack.Session
	s.key = rawKey
	return nil
}

// exchange 发一个帧并读回应答帧。
func (s *pushSession) exchange(f *FSFrame, data []byte) (*FSFrame, []byte, error) {
	pkt, err := EncodeFrame(f, data, s.key, FSAAD(FSRequest, s.sessionID), crypto.SealV3Raw)
	if err != nil {
		return nil, nil, fmt.Errorf("封装请求帧失败：%w", err)
	}
	raw, err := s.post(pkt, s.sessionID)
	if err != nil {
		return nil, nil, err
	}
	reply, payload, err := DecodeFrame(raw, s.key, FSAAD(FSResponse, s.sessionID), crypto.OpenV3Raw)
	if err != nil {
		return nil, nil, fmt.Errorf("解密应答帧失败：%w", err)
	}
	if reply.Type == FSFrameErr {
		return nil, nil, fmt.Errorf("文件节点拒绝：%s", reply.Error)
	}
	return reply, payload, nil
}

// post 发一个包并读回应答包。
func (s *pushSession) post(pkt []byte, sessionID string) ([]byte, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, s.endpoint, bytes.NewReader(pkt))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if sessionID != "" {
		req.Header.Set(SessionHeader, sessionID)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, FSHTTPFrameLimit))
	if err != nil {
		return nil, fmt.Errorf("读取应答失败：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("请求被拒（HTTP %d）%s", resp.StatusCode, serverMessage(raw))
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("应答为空")
	}
	return raw, nil
}

// serverMessage 从数据面的错误应答里取出可读原因（没有则为空串）。
//
// 数据面被拒时回的是 {"code":"400","message":"..."}，不是加密包——
// 把原因带出来，操作员才知道是凭据无效还是分区不开放。
func serverMessage(body []byte) string {
	var errResp struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &errResp) != nil || errResp.Message == "" {
		return ""
	}
	return "：" + errResp.Message
}
