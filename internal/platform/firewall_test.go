package platform

import (
	"strings"
	"testing"
)

func TestWindowsRules(t *testing.T) {
	rules := WindowsRules(Ports{HTTP: 8080, Exe: `C:\Program Files\Playline\playline.exe`, Soloist: `C:\Apps\Playline\playline-data\soloist\soloist.exe`})
	if len(rules) != 3 {
		t.Fatalf("got %d rules", len(rules))
	}
	joined := Quote(rules[0].Command)
	for _, want := range []string{"localport=8080", "profile=private", "dir=in", `program="C:\Program Files\Playline\playline.exe"`, `name="Playline TV (página)"`} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, r := range rules {
		c := strings.Join(r.Command, " ")
		if strings.Contains(c, "profile=public") || strings.Contains(c, "profile=any") {
			t.Errorf("rule open on public networks: %s", c)
		}
		if !strings.Contains(c, "program=") {
			t.Errorf("rule not tied to a program: %s", c)
		}
	}
	if len(WindowsRemove()) != 3 {
		t.Fatal("remove must cover every rule")
	}
}

func TestLinuxRules(t *testing.T) {
	ufw := UfwRules(Ports{HTTP: 8080})
	if len(ufw) != 2 || strings.Join(ufw[0].Command, " ") != "ufw allow proto tcp to any port 8080 comment Playline TV" {
		t.Fatalf("ufw: %v", ufw)
	}
	connect := UfwRules(Ports{HTTP: 8080, LAN: "192.168.1.0/24"})
	if len(connect) != 3 || strings.Join(connect[2].Command, " ") != "ufw allow from 192.168.1.0/24 to any port 1024:65535 proto tcp comment Playline TV Connect" {
		t.Fatalf("connect rule: %v", connect)
	}
	if rr := FirewalldRules(Ports{HTTP: 8080, LAN: "10.0.0.0/8"}); !strings.Contains(rr[2].Command[2], `source address="10.0.0.0/8"`) {
		t.Fatalf("firewalld connect: %v", rr)
	}
	fw := FirewalldRules(Ports{HTTP: 9000})
	if fw[0].Command[2] != "--add-port=9000/tcp" || fw[len(fw)-1].Command[1] != "--reload" {
		t.Fatalf("firewalld: %v", fw)
	}
}

func TestStretchPortJoinsThePageRule(t *testing.T) {
	p := Ports{HTTP: 8080, Stretch: 8081, Exe: `C:\x\playline.exe`}
	if c := Quote(WindowsRules(p)[0].Command); !strings.Contains(c, "localport=8080,8081") {
		t.Errorf("windows: %s", c)
	}
	if c := strings.Join(UfwRules(p)[0].Command, " "); c != "ufw allow proto tcp to any port 8080,8081 comment Playline TV" {
		t.Errorf("ufw: %s", c)
	}
	if c := strings.Join(FirewalldRules(p)[0].Command, " "); c != "firewall-cmd --permanent --add-port=8080/tcp --add-port=8081/tcp" {
		t.Errorf("firewalld: %s", c)
	}
}
