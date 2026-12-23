package netinfo

import "testing"

func TestHomeIPPrefersHomeNetwork(t *testing.T) {
	ifs := []Iface{
		{Name: "NordLynx", IPs: []string{"10.5.0.2"}},
		{Name: "vEthernet (WSL)", IPs: []string{"172.20.48.1"}},
		{Name: "Wi-Fi", IPs: []string{"192.168.1.10"}},
	}
	if got := HomeIP(ifs); got != "192.168.1.10" {
		t.Fatalf("got %s", got)
	}
	if got := HomeIP([]Iface{{Name: "eth0", IPs: []string{"10.0.0.5"}}, {Name: "docker0", IPs: []string{"172.17.0.1"}}}); got != "10.0.0.5" {
		t.Fatalf("got %s", got)
	}
	if got := HomeIP([]Iface{{Name: "eth0", IPs: []string{"8.8.8.8"}}}); got != "" {
		t.Fatalf("public address picked: %s", got)
	}
	if v := VPNs(ifs); len(v) != 1 || v[0] != "NordLynx" {
		t.Fatalf("vpns %v", v)
	}
}

func TestHomeSubnet(t *testing.T) {
	ifs := []Iface{
		{Name: "Radmin VPN", IPs: []string{"26.1.2.3"}, Nets: []string{"26.0.0.0/8"}},
		{Name: "Wi-Fi", IPs: []string{"192.168.1.10"}, Nets: []string{"192.168.1.0/24"}},
	}
	if got := HomeSubnet(ifs); got != "192.168.1.0/24" {
		t.Fatalf("got %q", got)
	}
	if got := HomeSubnet(nil); got != "" {
		t.Fatalf("got %q", got)
	}
}
