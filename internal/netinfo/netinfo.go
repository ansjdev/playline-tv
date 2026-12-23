// Package netinfo finds the home network address and spots VPNs that can hide Playline from the
// phone.
package netinfo

import (
	"fmt"
	"net"
	"sort"
	"strings"
)

// Iface is a network interface with its IPv4 addresses.
type Iface struct {
	Name string
	IPs  []string
	Nets []string // network of each IP, same order ("192.168.1.0/24")
	Up   bool
}

// Interfaces lists interfaces that are up and have IPv4 (loopback excluded).
func Interfaces() []Iface {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Iface
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		var ips, nets []string
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				ips = append(ips, n.IP.String())
				ones, _ := n.Mask.Size()
				nets = append(nets, fmt.Sprintf("%s/%d", n.IP.Mask(n.Mask), ones))
			}
		}
		if len(ips) > 0 {
			out = append(out, Iface{Name: i.Name, IPs: ips, Nets: nets, Up: true})
		}
	}
	return out
}

// vpnWords appear in the names of VPN and virtual adapters.
var vpnWords = []string{"vpn", "tun", "tap", "wg", "wireguard", "nordlynx", "tailscale", "zerotier",
	"hamachi", "radmin", "proton", "mullvad", "openvpn", "ppp", "utun", "cloudflare", "warp", "forti", "anyconnect", "globalprotect"}

// virtualWords are local virtual networks (Docker, WSL, VMs): not VPNs, but not home either.
var virtualWords = []string{"docker", "veth", "br-", "virbr", "vethernet", "wsl", "hyper-v", "vmware", "virtualbox", "vboxnet", "lxc", "cni", "flannel"}

func hasWord(name string, words []string) bool {
	n := strings.ToLower(name)
	for _, w := range words {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// IsVPN guesses from the adapter name.
func IsVPN(name string) bool { return hasWord(name, vpnWords) }

// IsVirtual guesses from the adapter name.
func IsVirtual(name string) bool { return hasWord(name, virtualWords) }

// IsPrivate reports whether ip is a home-network (RFC 1918) address.
func IsPrivate(ip string) bool {
	p := net.ParseIP(ip)
	return p != nil && p.To4() != nil && p.IsPrivate()
}

// HomeIP picks the address the TV and the phone can reach: 192.168.x first, then 10.x, then
// 172.16-31.x, skipping VPN and virtual adapters when possible.
// HomeSubnet returns the network of HomeIP ("192.168.1.0/24"), or "" if unknown.
func HomeSubnet(ifs []Iface) string {
	ip := HomeIP(ifs)
	for _, i := range ifs {
		for k, a := range i.IPs {
			if a == ip && k < len(i.Nets) {
				return i.Nets[k]
			}
		}
	}
	return ""
}

func HomeIP(ifs []Iface) string {
	type cand struct {
		ip    string
		score int
	}
	var cs []cand
	for _, i := range ifs {
		for _, ip := range i.IPs {
			if !IsPrivate(ip) {
				continue
			}
			score := 0
			switch {
			case strings.HasPrefix(ip, "192.168."):
				score = 30
			case strings.HasPrefix(ip, "10."):
				score = 20
			default:
				score = 10
			}
			if IsVPN(i.Name) {
				score -= 100
			}
			if IsVirtual(i.Name) {
				score -= 50
			}
			cs = append(cs, cand{ip, score})
		}
	}
	if len(cs) == 0 {
		return ""
	}
	sort.SliceStable(cs, func(a, b int) bool { return cs[a].score > cs[b].score })
	return cs[0].ip
}

// VPNs returns the names of VPN adapters that are up.
func VPNs(ifs []Iface) []string {
	var out []string
	for _, i := range ifs {
		if IsVPN(i.Name) {
			out = append(out, i.Name)
		}
	}
	return out
}
