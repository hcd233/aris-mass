//go:build linux || darwin

package router

import (
	"context"
	"crypto/tls"
	"golang.org/x/sys/unix"
	"net"
	"syscall"
	"time"
)

// fasthttp 的请求 ctx 不随远端 TCP 关闭。流写入期间只探测 socket，不消费数据、不向 SSE 注入心跳。
func watchGooglePeer(conn net.Conn, cancel context.CancelFunc) func() {
	if c, ok := conn.(*tls.Conn); ok {
		conn = c.NetConn()
	}
	c, ok := conn.(syscall.Conn)
	if !ok || cancel == nil {
		return func() {}
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return func() {}
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				gone := false
				err := raw.Control(func(fd uintptr) {
					var b [1]byte
					n, _, err := unix.Recvfrom(int(fd), b[:], unix.MSG_PEEK|unix.MSG_DONTWAIT)
					gone = err == nil && n == 0 || err == unix.ECONNRESET || err == unix.ENOTCONN
				})
				if gone || err != nil {
					cancel()
					return
				}
			}
		}
	}()
	return func() { close(done); <-stopped }
}
