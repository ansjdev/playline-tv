//go:build windows

package mdns

import (
	"net"
	"syscall"
)

func setTTL(c *net.UDPConn, ttl int) {
	if rc, err := c.SyscallConn(); err == nil {
		rc.Control(func(fd uintptr) {
			syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, syscall.IP_MULTICAST_TTL, ttl)
		})
	}
}
