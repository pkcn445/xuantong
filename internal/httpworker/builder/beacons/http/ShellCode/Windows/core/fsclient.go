package core

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"

	"github.com/gorilla/websocket"

	"trojan_for_windows/config"
	"trojan_for_windows/tools"
)

// 文件面协议的帧格式与常量在 tools/fsproto.go：它与服务端 pkg/beacondp 逐字节
// 一致（由 internal/httpworker/builder 下的 parity 测试守护）。
//
// 本文件是**传输外壳**：HTTP 与 WebSocket 各一套收发字节的方式，帧的编解码、
// 握手流程与取件/推送状态机只有一份（下面的 exchange 与 pull/push 循环）。
//
// 传输方式在编译期由 config.FILE_TRANSPORT 定死（编译期常量）：产物里只有
// 所选传输的那一套路径，另一套被编译器裁掉。

const (
	// fsTransportHTTP 与 fsTransportWS 是文件收发的两种传输。
	fsTransportHTTP = "http"
	fsTransportWS   = "ws"
)

// fsClient 是一次文件传输的客户端会话。
type fsClient struct {
	transport string
	endpoint  string
	route     string

	httpClient *http.Client
	conn       *websocket.Conn

	sessionID string
	key       []byte
	// total 是握手应答回带的对象总长度（拉取方向；推送方向为 0）。
	total int64
}

// newFSClient 建立客户端连接（HTTP 走 profile 的客户端，WS 直接拨号）。
// 握手在 handshake 里做。
func newFSClient(transport, addr, route string) (*fsClient, error) {
	c := &fsClient{transport: transport, route: route}
	switch transport {
	case fsTransportWS:
		u := "ws://" + addr + "/api/v1" + route
		conn, err := dialDataPlane(u, dataPlaneWSHeaders())
		if err != nil {
			return nil, fmt.Errorf("连接文件节点失败：%v", err)
		}
		c.conn = conn
	case fsTransportHTTP:
		c.endpoint = resourceURL(addr, "http", route)
		c.httpClient = dataPlaneClient
	default:
		return nil, fmt.Errorf("未知的文件传输方式：%s", transport)
	}
	return c, nil
}

// close 关闭底层连接。
func (c *fsClient) close() {
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
}

// handshake 完成凭据握手：以一次性凭据加密握手首帧，换取会话标识与会话密钥。
//
// 凭据由文件节点铸造、单次使用，握手即消费；凭据本体不出现在任何明文通道。
// 握手应答同样以凭据加密（此刻会话密钥还没确立）。
func (c *fsClient) handshake(credential, op string) error {
	key, ok := tools.FSKey(credential)
	if !ok {
		return fmt.Errorf("凭据格式非法")
	}
	hello, err := tools.NewHelloFrame(credential, op)
	if err != nil {
		return err
	}
	pkt, err := tools.EncodeFrame(hello, nil, key, tools.FSAAD(tools.FSRequest, ""), tools.SealV3Raw)
	if err != nil {
		return fmt.Errorf("加密握手帧失败：%v", err)
	}
	raw, err := c.roundTrip(pkt, "")
	if err != nil {
		return fmt.Errorf("文件节点握手失败：%v", err)
	}
	ack, _, err := tools.DecodeFrame(raw, key, tools.FSAAD(tools.FSResponse, ""), tools.OpenV3Raw)
	if err != nil {
		// 握手被拒时节点只能明文回报原因（此时它没有可用的加密密钥）。
		if reason := plainErrorMessage(raw); reason != "" {
			return fmt.Errorf("%s", reason)
		}
		return fmt.Errorf("握手应答解密失败：%v", err)
	}
	if ack.Error != "" {
		return fmt.Errorf("%s", ack.Error)
	}
	if ack.Session == "" || ack.Key == "" {
		return fmt.Errorf("握手应答缺少会话信息")
	}
	skey, err := hex.DecodeString(ack.Key)
	if err != nil || len(skey) != 16 {
		return fmt.Errorf("会话密钥非法")
	}
	c.sessionID = ack.Session
	c.key = skey
	c.total = ack.Total
	return nil
}

// totalSize 返回握手应答回带的对象总长度（拉取方向）。
func (c *fsClient) totalSize() int64 {
	return c.total
}

// exchange 发一帧并读回应答帧。
func (c *fsClient) exchange(f *tools.FSFrame, data []byte) (*tools.FSFrame, []byte, error) {
	pkt, err := tools.EncodeFrame(f, data, c.key, tools.FSAAD(tools.FSRequest, c.sessionID), tools.SealV3Raw)
	if err != nil {
		return nil, nil, fmt.Errorf("封装请求帧失败：%v", err)
	}
	raw, err := c.roundTrip(pkt, c.sessionID)
	if err != nil {
		return nil, nil, err
	}
	reply, payload, err := tools.DecodeFrame(raw, c.key, tools.FSAAD(tools.FSResponse, c.sessionID), tools.OpenV3Raw)
	if err != nil {
		return nil, nil, fmt.Errorf("解密应答帧失败：%v", err)
	}
	if reply.Type == tools.FSFrameErr {
		return nil, nil, fmt.Errorf("文件节点拒绝：%s", reply.Error)
	}
	return reply, payload, nil
}

// roundTrip 发一个包并读回一个包。
func (c *fsClient) roundTrip(pkt []byte, sessionID string) ([]byte, error) {
	if c.transport == fsTransportWS {
		if err := c.conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
			return nil, fmt.Errorf("发送数据失败：%v", err)
		}
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			return nil, fmt.Errorf("读取数据失败：%v", err)
		}
		return msg, nil
	}
	req, err := http.NewRequest("POST", c.endpoint, bytes.NewReader(pkt))
	if err != nil {
		return nil, fmt.Errorf("创建请求失败：%v", err)
	}
	config.PROFILE.ApplyHeaders(req)
	if sessionID != "" {
		req.Header.Set(tools.SessionHeader, sessionID)
	}
	// HostHeader 只用于控制面域前置；fileworker 数据面必须使用实际地址。
	req.Host = ""
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP 请求失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("文件节点拒绝：%s", httpErrorMessage(resp.Body))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, tools.FSHTTPFrameLimit))
	if err != nil {
		return nil, fmt.Errorf("读取应答失败：%v", err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("文件节点返回空应答")
	}
	return raw, nil
}

// pullStream 按帧内偏移把对象分片交给回调处理。
//
// total 是握手应答回带的对象总长度；取满即结束。分片按请求顺序到达，
// 偏移由本端推进。
func (c *fsClient) pullStream(total int64, onChunk func(offset int64, data []byte) error) error {
	var offset int64
	for offset < total {
		reply, data, err := c.exchange(&tools.FSFrame{
			Type:   tools.FSFrameGet,
			Offset: offset,
			Total:  total,
		}, nil)
		if err != nil {
			return err
		}
		switch reply.Type {
		case tools.FSFrameChunk:
			if len(data) == 0 {
				return fmt.Errorf("文件节点返回空分片")
			}
			if err := onChunk(offset, data); err != nil {
				return err
			}
			offset += int64(len(data))
		case tools.FSFrameEnd:
			return nil
		default:
			return fmt.Errorf("文件节点返回意外帧：%s", reply.Type)
		}
	}
	return nil
}

// pullObject 把对象拉到 dest（按帧内偏移写入）。
func (c *fsClient) pullObject(dest io.WriterAt, total int64) error {
	return c.pullStream(total, func(offset int64, data []byte) error {
		if _, err := dest.WriteAt(data, offset); err != nil {
			return fmt.Errorf("写入落地文件失败：%v", err)
		}
		return nil
	})
}

// pushObject 把 src 的内容推到文件节点，返回最终落盘的对象 key。
func (c *fsClient) pushObject(src io.Reader, size int64, name, extra string) (string, error) {
	reply, _, err := c.exchange(&tools.FSFrame{
		Type:  tools.FSFrameOpen,
		Name:  name,
		Extra: extra,
		Total: size,
	}, nil)
	if err != nil {
		return "", err
	}
	if reply.Type != tools.FSFrameOpenOK {
		return "", fmt.Errorf("文件节点拒绝打开传输：%s", reply.Type)
	}
	objectKey := reply.ObjectKey

	buf := make([]byte, c.chunkSize())
	var offset int64
	for offset < size {
		n, err := readChunk(src, buf)
		if n > 0 {
			chunk := buf[:n]
			reply, _, err = c.exchange(&tools.FSFrame{
				Type:   tools.FSFrameChunk,
				Seq:    offset / int64(c.chunkSize()),
				Offset: offset,
				Length: int64(n),
				Total:  size,
			}, chunk)
			if err != nil {
				return "", err
			}
			if reply.Type != tools.FSFrameChunkOK {
				return "", fmt.Errorf("文件节点拒绝分片：%s", reply.Type)
			}
			offset += int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("读取待推送文件失败：%v", err)
		}
	}
	reply, _, err = c.exchange(&tools.FSFrame{Type: tools.FSFrameEnd, Total: offset}, nil)
	if err != nil {
		return "", err
	}
	if reply.Type != tools.FSFrameEndOK {
		return "", fmt.Errorf("文件节点拒绝结束传输：%s", reply.Type)
	}
	if reply.ObjectKey != "" {
		objectKey = reply.ObjectKey
	}
	return objectKey, nil
}

// chunkSize 返回该传输的分片数据块长（不含协议开销）。
func (c *fsClient) chunkSize() int {
	if c.transport == fsTransportWS {
		return tools.FSWSChunkSize
	}
	return tools.FSHTTPChunkSize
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

// plainErrorMessage 从明文错误回包里取出可读原因（没有则为空串）。
//
// 文件节点在无法确定凭据时没有可用的加密密钥，只能明文回
// {"code":"400","message":"..."}；把它带出来，操作员才知道是凭据无效还是
// 分区不开放。
func plainErrorMessage(raw []byte) string {
	return httpErrorMessage(bytes.NewReader(raw))
}
