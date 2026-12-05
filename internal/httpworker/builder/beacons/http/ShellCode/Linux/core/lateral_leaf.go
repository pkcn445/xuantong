package core

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"trojan_for_linux/config"
	lat "trojan_for_linux/core/lateral"
)

var (
	leafLinkMu sync.Mutex
	leafLink   *lat.Link
)

// lateralDialContext 是控制面 HTTP 客户端的 DialContext：横向载荷不直连
// SERVER:PORT，而是打开链路 stream；底层链路按需建立并在断开后重建。
func lateralDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	lk, err := ensureLateralLink()
	if err != nil {
		return nil, err
	}
	return lk.OpenStream(lat.PurposeControl, "")
}

func ensureLateralLink() (*lat.Link, error) {
	leafLinkMu.Lock()
	defer leafLinkMu.Unlock()
	if leafLink != nil {
		return leafLink, nil
	}
	conn, err := dialLateralTransport()
	if err != nil {
		return nil, err
	}
	timeout := config.LATERAL.ConnectTimeout
	if timeout <= 0 {
		timeout = 10
	}
	lk, err := lat.NewClient(conn, lat.Config{
		LinkID: config.LATERAL.LinkID, LinkKey: config.LATERAL.LinkKey,
		Transport: config.LATERAL.Transport, Direction: config.LATERAL.Direction,
		Address: config.LATERAL.Address, BeaconID: CurrentBeaconID(),
		ConnectTimeout: time.Duration(timeout) * time.Second,
	})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	leafLink = lk
	go func() {
		<-lk.Done()
		leafLinkMu.Lock()
		if leafLink == lk {
			leafLink = nil
		}
		leafLinkMu.Unlock()
	}()
	return lk, nil
}

func dialLateralTransport() (net.Conn, error) {
	switch config.LATERAL.Transport + "/" + config.LATERAL.Direction {
	case "tcp/bind":
		ln, err := net.Listen("tcp", config.LATERAL.Address)
		if err != nil {
			return nil, err
		}
		defer ln.Close()
		if tl, ok := ln.(*net.TCPListener); ok {
			_ = tl.SetDeadline(time.Now().Add(30 * time.Second))
		}
		return ln.Accept()
	case "tcp/reverse":
		return net.DialTimeout("tcp", config.LATERAL.Address, 10*time.Second)
	case "smb/reverse":
		return nil, errors.New("Linux 不支持 SMB 横向传输")
	default:
		return nil, errors.New("当前平台不支持的横向传输：" + config.LATERAL.Transport + "/" + config.LATERAL.Direction)
	}
}
