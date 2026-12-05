package lateral

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

type role uint8

const (
	roleClient role = 1 // 叶子，HELLO 发起方
	roleServer role = 2 // 监听器节点，HELLO 应答方
)

const (
	handshakeTypeHello uint8 = 1
	handshakeTypeAck   uint8 = 2
	handshakeMaxBody         = 512
)

// LinkClosedError 是 LINK_CLOSE 携带的关闭原因。
type LinkClosedError struct {
	Code   uint16
	Reason string
}

func (e *LinkClosedError) Error() string {
	return fmt.Sprintf("链路已关闭（code=%d）：%s", e.Code, e.Reason)
}

// Retryable 表示叶子是否应重连。
func (e *LinkClosedError) Retryable() bool {
	switch e.Code {
	case CodeTooManyStreams, CodeFlowControl, CodeTimeout, CodeInternal:
		return true
	default:
		return false
	}
}

type openResult struct {
	stream *Stream
	err    error
}

// Link 是一条已完成握手的 xt-lateral/v1 链路。
type Link struct {
	conn net.Conn
	cfg  Config
	role role

	writeAEAD cipher.AEAD
	readAEAD  cipher.AEAD
	writeDir  uint32
	readDir   uint32

	wmu      sync.Mutex
	seqWrite uint64

	rmu     sync.Mutex
	seqRead uint64

	smu      sync.Mutex
	streams  map[uint32]*Stream
	nextID   uint32
	openWait map[uint32]chan openResult

	stream0Claimed bool

	acceptCh chan *Stream

	closeCh   chan struct{}
	closeOnce sync.Once
	errMu     sync.Mutex
	err       error

	connectHandler func(target string) (net.Conn, error)
}

// NewClient 在已有字节流上作为叶子（发起方）完成握手。
func NewClient(conn net.Conn, cfg Config) (*Link, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.BeaconID) == "" {
		return nil, errors.New("叶子握手缺少 BeaconID")
	}
	l := &Link{conn: conn, cfg: cfg, role: roleClient}
	nonceC, nonceS, ackCaps, err := l.clientHandshake()
	if err != nil {
		return nil, err
	}
	if err := l.finishHandshake(nonceC, nonceS, ackCaps); err != nil {
		return nil, err
	}
	l.installStream0(false)
	go l.readLoop()
	return l, nil
}

// NewServer 在已有字节流上作为监听器节点（应答方）完成握手。
func NewServer(conn net.Conn, cfg Config) (*Link, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	l := &Link{conn: conn, cfg: cfg, role: roleServer}
	nonceC, nonceS, err := l.serverHandshake()
	if err != nil {
		return nil, err
	}
	if err := l.finishHandshake(nonceC, nonceS, nil); err != nil {
		return nil, err
	}
	l.installStream0(true)
	go l.readLoop()
	return l, nil
}

func (l *Link) finishHandshake(nonceC, nonceS []byte, _ []string) error {
	psk, err := decodeLinkKey(l.cfg.LinkKey)
	if err != nil {
		return err
	}
	linkID, err := decodeLinkID(l.cfg.LinkID)
	if err != nil {
		return err
	}
	kC2S, kS2C := deriveKeys(psk, linkID, nonceC, nonceS)
	kc, err := newAEAD(kC2S)
	if err != nil {
		return err
	}
	ks, err := newAEAD(kS2C)
	if err != nil {
		return err
	}
	if l.role == roleClient {
		l.writeAEAD, l.readAEAD = kc, ks
		l.writeDir, l.readDir = 1, 2
		l.nextID = 1
	} else {
		l.writeAEAD, l.readAEAD = ks, kc
		l.writeDir, l.readDir = 2, 1
		l.nextID = 2
	}
	l.streams = make(map[uint32]*Stream)
	l.openWait = make(map[uint32]chan openResult)
	l.acceptCh = make(chan *Stream, 16)
	l.closeCh = make(chan struct{})
	l.seqWrite = 1
	l.seqRead = 1
	return nil
}

func (l *Link) installStream0(accept bool) {
	s := newStream(l, 0, PurposeControl)
	l.smu.Lock()
	l.streams[0] = s
	l.smu.Unlock()
	if accept {
		l.acceptCh <- s
	}
}

func (l *Link) clientHandshake() (nonceC, nonceS []byte, caps []string, err error) {
	deadline := time.Now().Add(l.cfg.ConnectTimeout)
	_ = l.conn.SetDeadline(deadline)
	defer func() { _ = l.conn.SetDeadline(time.Time{}) }()

	psk, err := decodeLinkKey(l.cfg.LinkKey)
	if err != nil {
		return nil, nil, nil, err
	}
	linkID, err := decodeLinkID(l.cfg.LinkID)
	if err != nil {
		return nil, nil, nil, err
	}
	nonceC = make([]byte, 32)
	if _, err := rand.Read(nonceC); err != nil {
		return nil, nil, nil, err
	}
	body := buildHello(l.cfg.BeaconID, linkID, nonceC, l.cfg.Features)
	mac := signHandshake(psk, []byte("xtlateral-hello-v1"), body)
	if err := writeHandshake(l.conn, body, mac); err != nil {
		return nil, nil, nil, err
	}
	ackBody, ackMAC, err := readHandshake(l.conn)
	if err != nil {
		return nil, nil, nil, err
	}
	want := signHandshake(psk, append([]byte("xtlateral-ack-v1"), nonceC...), ackBody)
	if !hmacEqual(want, ackMAC) {
		return nil, nil, nil, errAuth
	}
	nonceS, caps, err = parseAck(ackBody)
	if err != nil {
		return nil, nil, nil, err
	}
	return nonceC, nonceS, caps, nil
}

func (l *Link) serverHandshake() (nonceC, nonceS []byte, err error) {
	deadline := time.Now().Add(l.cfg.ConnectTimeout)
	_ = l.conn.SetDeadline(deadline)
	defer func() { _ = l.conn.SetDeadline(time.Time{}) }()

	psk, err := decodeLinkKey(l.cfg.LinkKey)
	if err != nil {
		return nil, nil, err
	}
	linkID, err := decodeLinkID(l.cfg.LinkID)
	if err != nil {
		return nil, nil, err
	}
	body, mac, err := readHandshake(l.conn)
	if err != nil {
		return nil, nil, err
	}
	want := signHandshake(psk, []byte("xtlateral-hello-v1"), body)
	if !hmacEqual(want, mac) {
		return nil, nil, errAuth
	}
	beaconID, gotLinkID, nonceC, ts, _, err := parseHello(body)
	if err != nil {
		return nil, nil, err
	}
	if beaconID == "" || !hmacEqual(linkID, gotLinkID) {
		return nil, nil, errAuth
	}
	if !validTimestamp(ts, time.Now()) {
		return nil, nil, errors.New("链路握手时间戳超出窗口")
	}
	nonceS = make([]byte, 32)
	if _, err := rand.Read(nonceS); err != nil {
		return nil, nil, err
	}
	ackBody := buildAck(nonceS, nil)
	ackMAC := signHandshake(psk, append([]byte("xtlateral-ack-v1"), nonceC...), ackBody)
	if err := writeHandshake(l.conn, ackBody, ackMAC); err != nil {
		return nil, nil, err
	}
	return nonceC, nonceS, nil
}

func buildHello(beaconID string, linkID, nonce []byte, features []string) []byte {
	caps := strings.Join(features, ",")
	if len(beaconID) > 64 {
		beaconID = beaconID[:64]
	}
	if len(caps) > 255 {
		caps = caps[:255]
	}
	body := make([]byte, 0, 4+len(beaconID)+16+32+8+2+len(caps))
	body = append(body, 1, handshakeTypeHello, 0, byte(len(beaconID)))
	body = append(body, beaconID...)
	body = append(body, linkID...)
	body = append(body, nonce...)
	body = append(body, be64(uint64(time.Now().Unix()))...)
	body = append(body, byte(len(caps)>>8), byte(len(caps)))
	body = append(body, caps...)
	return body
}

func buildAck(nonce []byte, features []string) []byte {
	caps := strings.Join(features, ",")
	if len(caps) > 255 {
		caps = caps[:255]
	}
	body := make([]byte, 0, 4+32+8+2+len(caps))
	body = append(body, 1, handshakeTypeAck, 0, 0)
	body = append(body, nonce...)
	body = append(body, be64(uint64(time.Now().Unix()))...)
	body = append(body, byte(len(caps)>>8), byte(len(caps)))
	body = append(body, caps...)
	return body
}

func parseHello(body []byte) (beaconID string, linkID, nonce []byte, ts int64, caps []string, err error) {
	if len(body) < 4 || body[0] != 1 || body[1] != handshakeTypeHello {
		return "", nil, nil, 0, nil, errors.New("HELLO 版本/类型非法")
	}
	n := int(body[3])
	if len(body) < 4+n+16+32+8+2 {
		return "", nil, nil, 0, nil, errors.New("HELLO 长度不足")
	}
	beaconID = string(body[4 : 4+n])
	p := 4 + n
	linkID = body[p : p+16]
	p += 16
	nonce = body[p : p+32]
	p += 32
	ts = int64(binary.BigEndian.Uint64(body[p : p+8]))
	p += 8
	cl := int(binary.BigEndian.Uint16(body[p : p+2]))
	p += 2
	if len(body) < p+cl {
		return "", nil, nil, 0, nil, errors.New("HELLO caps 长度不足")
	}
	if cl > 0 {
		caps = strings.Split(string(body[p:p+cl]), ",")
	}
	return beaconID, linkID, nonce, ts, caps, nil
}

func parseAck(body []byte) (nonce []byte, caps []string, err error) {
	if len(body) < 4 || body[0] != 1 || body[1] != handshakeTypeAck {
		return nil, nil, errors.New("HELLO_ACK 版本/类型非法")
	}
	if len(body) < 4+32+8+2 {
		return nil, nil, errors.New("HELLO_ACK 长度不足")
	}
	nonce = body[4 : 4+32]
	p := 4 + 32
	ts := int64(binary.BigEndian.Uint64(body[p : p+8]))
	p += 8
	cl := int(binary.BigEndian.Uint16(body[p : p+2]))
	p += 2
	if len(body) < p+cl {
		return nil, nil, errors.New("HELLO_ACK caps 长度不足")
	}
	if !validTimestamp(ts, time.Now()) {
		return nil, nil, errors.New("HELLO_ACK 时间戳超出窗口")
	}
	if cl > 0 {
		caps = strings.Split(string(body[p:p+cl]), ",")
	}
	return nonce, caps, nil
}

func writeHandshake(w io.Writer, body, mac []byte) error {
	if len(body) > handshakeMaxBody {
		return errors.New("握手 body 过大")
	}
	buf := make([]byte, 2+len(body)+len(mac))
	binary.BigEndian.PutUint16(buf[0:2], uint16(len(body)))
	copy(buf[2:], body)
	copy(buf[2+len(body):], mac)
	_, err := w.Write(buf)
	return err
}

func readHandshake(r io.Reader) (body, mac []byte, err error) {
	var n [2]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, nil, err
	}
	l := int(binary.BigEndian.Uint16(n[:]))
	if l == 0 || l > handshakeMaxBody {
		return nil, nil, errors.New("握手 body 长度非法")
	}
	buf := make([]byte, l+32)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, nil, err
	}
	return buf[:l], buf[l:], nil
}

func hmacEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := range a {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// AcceptStream 返回下一条控制面 stream（stream 0 或 OPEN(control)）。
func (l *Link) AcceptStream() (*Stream, error) {
	select {
	case s := <-l.acceptCh:
		return s, nil
	case <-l.closeCh:
		return nil, l.Err()
	}
}

// OpenStream 打开一条新 stream；purpose 为 control 时返回可读写的连接。
// connect/relay 需要监听器节点侧处理器，v1 SDK 默认拒绝。
func (l *Link) OpenStream(purpose uint8, target string) (*Stream, error) {
	if purpose == PurposeControl {
		l.smu.Lock()
		if l.role == roleClient && !l.stream0Claimed {
			l.stream0Claimed = true
			s := l.streams[0]
			l.smu.Unlock()
			if s == nil {
				return nil, errors.New("stream 0 不存在")
			}
			return s, nil
		}
		l.smu.Unlock()
	}
	id := l.allocStreamID()
	s := newStream(l, id, purpose)
	l.smu.Lock()
	l.streams[id] = s
	wait := make(chan openResult, 1)
	l.openWait[id] = wait
	l.smu.Unlock()

	payload := make([]byte, 1+2+len(target))
	payload[0] = purpose
	binary.BigEndian.PutUint16(payload[1:3], uint16(len(target)))
	copy(payload[3:], target)
	if err := l.sendFrame(frameOpen, 0, id, payload); err != nil {
		l.removeStream(id)
		return nil, err
	}
	select {
	case r := <-wait:
		if r.err != nil {
			l.removeStream(id)
			return nil, r.err
		}
		return r.stream, nil
	case <-l.closeCh:
		return nil, l.Err()
	case <-time.After(l.cfg.ConnectTimeout):
		l.removeStream(id)
		return nil, errors.New("打开 stream 超时")
	}
}

func (l *Link) allocStreamID() uint32 {
	l.smu.Lock()
	defer l.smu.Unlock()
	for {
		id := l.nextID
		l.nextID += 2
		if id == 0 {
			continue
		}
		if _, ok := l.streams[id]; !ok {
			return id
		}
	}
}

func (l *Link) removeStream(id uint32) {
	l.smu.Lock()
	delete(l.streams, id)
	delete(l.openWait, id)
	l.smu.Unlock()
}

func (l *Link) stream(id uint32) *Stream {
	l.smu.Lock()
	defer l.smu.Unlock()
	return l.streams[id]
}

func (l *Link) sendFrame(typ uint8, flags uint16, streamID uint32, payload []byte) error {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	select {
	case <-l.closeCh:
		return l.Err()
	default:
	}
	seq := l.seqWrite
	l.seqWrite++
	if err := writeFrame(l.conn, l.writeAEAD, seq, l.writeDir, frame{typ: typ, flags: flags, streamID: streamID, payload: payload}); err != nil {
		l.fail(err)
		return err
	}
	return nil
}

func (l *Link) readLoop() {
	for {
		seq := l.seqRead
		f, err := readFrame(l.conn, l.readAEAD, seq, l.readDir)
		if err != nil {
			l.fail(err)
			return
		}
		l.seqRead++
		if err := l.dispatch(f); err != nil {
			l.fail(err)
			return
		}
	}
}

func (l *Link) dispatch(f frame) error {
	switch f.typ {
	case frameData:
		s := l.stream(f.streamID)
		if s == nil {
			_ = l.sendFrame(frameClose, 0, f.streamID, closePayload(CodeProtocolError, "unknown stream"))
			return nil
		}
		s.push(f.payload, f.flags&1 != 0)
	case frameWindow:
		if len(f.payload) != 4 {
			return errors.New("WINDOW 长度非法")
		}
		if s := l.stream(f.streamID); s != nil {
			s.addWindow(int64(binary.BigEndian.Uint32(f.payload)))
		}
	case frameOpen:
		if len(f.payload) < 3 {
			return errors.New("OPEN 长度非法")
		}
		purpose := f.payload[0]
		n := int(binary.BigEndian.Uint16(f.payload[1:3]))
		if len(f.payload) < 3+n {
			return errors.New("OPEN target 长度非法")
		}
		target := string(f.payload[3 : 3+n])
		_ = target
		if purpose != PurposeControl {
			_ = l.sendFrame(frameOpenErr, 0, f.streamID, closePayload(CodeTargetDenied, "purpose not supported"))
			return nil
		}
		s := newStream(l, f.streamID, purpose)
		l.smu.Lock()
		l.streams[f.streamID] = s
		l.smu.Unlock()
		select {
		case l.acceptCh <- s:
		case <-l.closeCh:
			return l.Err()
		}
		_ = l.sendFrame(frameOpenOK, 0, f.streamID, closePayload(CodeOK, "ok"))
	case frameOpenOK:
		l.signalOpen(f.streamID, nil, nil)
	case frameOpenErr:
		code, reason := parseClosePayload(f.payload)
		l.signalOpen(f.streamID, &LinkClosedError{Code: code, Reason: reason}, nil)
	case frameClose:
		code, reason := parseClosePayload(f.payload)
		if s := l.stream(f.streamID); s != nil {
			s.remoteClose(&LinkClosedError{Code: code, Reason: reason})
			l.removeStream(f.streamID)
		}
	case framePing:
		_ = l.sendFrame(framePong, 0, 0, f.payload)
	case framePong:
		// 保活应答，无需处理。
	case frameGoAway:
		// 不再接受新 stream；已有 stream 继续。
	case frameLinkClose:
		code, reason := parseClosePayload(f.payload)
		return &LinkClosedError{Code: code, Reason: reason}
	default:
		return fmt.Errorf("未知链路帧类型：0x%x", f.typ)
	}
	return nil
}

func (l *Link) signalOpen(id uint32, err error, s *Stream) {
	l.smu.Lock()
	ch := l.openWait[id]
	delete(l.openWait, id)
	l.smu.Unlock()
	if ch == nil {
		return
	}
	if s == nil && err == nil {
		l.smu.Lock()
		s = l.streams[id]
		l.smu.Unlock()
	}
	ch <- openResult{stream: s, err: err}
}

func parseClosePayload(p []byte) (uint16, string) {
	if len(p) < 2 {
		return CodeProtocolError, ""
	}
	return binary.BigEndian.Uint16(p[0:2]), string(p[2:])
}

func (l *Link) fail(err error) {
	l.closeOnce.Do(func() {
		l.errMu.Lock()
		l.err = err
		l.errMu.Unlock()
		close(l.closeCh)
		_ = l.conn.Close()
		l.smu.Lock()
		streams := make([]*Stream, 0, len(l.streams))
		for _, s := range l.streams {
			streams = append(streams, s)
		}
		l.streams = make(map[uint32]*Stream)
		l.smu.Unlock()
		for _, s := range streams {
			s.remoteClose(err)
		}
	})
}

// Close 发送 LINK_CLOSE 并关闭链路。
func (l *Link) Close() error {
	_ = l.sendFrame(frameLinkClose, 0, 0, closePayload(CodeOK, "closed"))
	l.fail(io.EOF)
	return nil
}

// CloseWithCode 发送指定 LINK_CLOSE 并关闭链路。
func (l *Link) CloseWithCode(code uint16, reason string) error {
	_ = l.sendFrame(frameLinkClose, 0, 0, closePayload(code, reason))
	l.fail(&LinkClosedError{Code: code, Reason: reason})
	return nil
}

// Err 返回链路关闭原因。
func (l *Link) Err() error {
	l.errMu.Lock()
	defer l.errMu.Unlock()
	if l.err != nil {
		return l.err
	}
	return io.EOF
}

// Wait 等待链路关闭。
func (l *Link) Wait() { <-l.closeCh }

// Done 返回链路关闭信号。
func (l *Link) Done() <-chan struct{} { return l.closeCh }

// SetConnectHandler 设置 OPEN(connect) 处理器；未设置时一律拒绝。
func (l *Link) SetConnectHandler(fn func(target string) (net.Conn, error)) {
	l.connectHandler = fn
}

func (l *Link) localAddr() net.Addr {
	if a := l.conn.LocalAddr(); a != nil {
		return a
	}
	return lateralAddr("lateral-local")
}

func (l *Link) remoteAddr() net.Addr {
	if a := l.conn.RemoteAddr(); a != nil {
		return a
	}
	return lateralAddr("lateral-remote")
}

type lateralAddr string

func (a lateralAddr) Network() string { return "lateral" }
func (a lateralAddr) String() string  { return string(a) }
