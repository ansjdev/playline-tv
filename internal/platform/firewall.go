// Package platform holds what differs per operating system: firewall rules and the network
// profile check.
package platform

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// RulePrefix starts the name of every rule Playline creates, so remove finds them all.
const RulePrefix = "Playline TV"

// Ports are what the firewall must let in from the home network.
type Ports struct {
	HTTP    int    // the TV page and the audio (TCP)
	Stretch int    // the stretched site (TCP); 0 = none
	LAN     string // home network ("192.168.1.0/24"): the Soloist picks a new Connect port on each start
	Exe     string // playline executable (Windows program rules)
	Soloist string // soloist executable (Windows program rules)
}

// tcp lists the TCP ports the TV opens: the page, and the stretched site when there is one.
func (p Ports) tcp() []string {
	out := []string{strconv.Itoa(p.HTTP)}
	if p.Stretch > 0 && p.Stretch != p.HTTP {
		out = append(out, strconv.Itoa(p.Stretch))
	}
	return out
}

func pageWhat(p Ports) string {
	if len(p.tcp()) > 1 {
		return fmt.Sprintf("TCP %d e %d: a TV abre a página, baixa o som e o site esticado", p.HTTP, p.Stretch)
	}
	return fmt.Sprintf("TCP %d: a TV abre a página e baixa o som", p.HTTP)
}

// Rule is one firewall rule, described for people and as a command.
type Rule struct {
	Name    string
	What    string // shown before asking
	Command []string
}

// WindowsRules returns the netsh commands: inbound, Private profile only, tied to our programs.
func WindowsRules(p Ports) []Rule {
	add := func(name string, args ...string) []string {
		return append([]string{"netsh", "advfirewall", "firewall", "add", "rule", "name=" + name, "dir=in", "action=allow", "profile=private"}, args...)
	}
	page := RulePrefix + " (página)"
	mdns := RulePrefix + " (descoberta)"
	conn := RulePrefix + " (Spotify Connect)"
	rules := []Rule{
		{page, pageWhat(p),
			add(page, "protocol=TCP", "localport="+strings.Join(p.tcp(), ","), "program="+p.Exe)},
		{mdns, "UDP 5353: o celular acha o aparelho na lista do Spotify",
			add(mdns, "protocol=UDP", "localport=5353", "program="+p.Exe)},
	}
	if p.Soloist != "" {
		rules = append(rules, Rule{conn, "Soloist (porta que ele escolhe a cada início): o celular entrega a música pro aparelho",
			add(conn, "program="+p.Soloist)})
	}
	return rules
}

// ProgramRule is one enabled inbound Windows rule tied to a program: ours, or the one the Windows
// "allow access" prompt creates.
type ProgramRule struct {
	Program string // full path, environment variables expanded
	Allow   bool   // false = block
	Profile string // "Any" or a list such as "Private, Public"
}

// ProgramAllowed decides from the rules whether Windows lets the home network reach program on
// profile (Public, Private or Domain): an allow rule for that profile and no block rule, since a
// block always wins.
func ProgramAllowed(rules []ProgramRule, program, profile string) (allowed, blocked bool) {
	want := strings.ToLower(filepath.Clean(program))
	for _, r := range rules {
		if strings.ToLower(filepath.Clean(r.Program)) != want {
			continue
		}
		if !strings.EqualFold(r.Profile, "Any") && !strings.Contains(strings.ToLower(r.Profile), strings.ToLower(profile)) {
			continue
		}
		if r.Allow {
			allowed = true
		} else {
			blocked = true
		}
	}
	return allowed && !blocked, blocked
}

// WindowsRemove returns the commands that delete every Playline rule.
func WindowsRemove() [][]string {
	var out [][]string
	for _, n := range []string{"(página)", "(descoberta)", "(Spotify Connect)"} {
		out = append(out, []string{"netsh", "advfirewall", "firewall", "delete", "rule", "name=" + RulePrefix + " " + n})
	}
	return out
}

// UfwRules returns the ufw commands (run with sudo).
func UfwRules(p Ports) []Rule {
	rules := []Rule{
		{"page", pageWhat(p),
			[]string{"ufw", "allow", "proto", "tcp", "to", "any", "port", strings.Join(p.tcp(), ","), "comment", RulePrefix}},
		{"mdns", "UDP 5353: o celular acha o aparelho na lista do Spotify",
			[]string{"ufw", "allow", "proto", "udp", "to", "any", "port", "5353", "comment", RulePrefix + " mDNS"}},
	}
	if p.LAN != "" {
		rules = append(rules, Rule{"connect", connectWhat(p.LAN),
			[]string{"ufw", "allow", "from", p.LAN, "to", "any", "port", "1024:65535", "proto", "tcp", "comment", RulePrefix + " Connect"}})
	}
	return rules
}

// FirewalldRules returns the firewall-cmd commands (run with sudo).
func FirewalldRules(p Ports) []Rule {
	var add []string
	for _, port := range p.tcp() {
		add = append(add, "--add-port="+port+"/tcp")
	}
	rules := []Rule{
		{"page", pageWhat(p), append([]string{"firewall-cmd", "--permanent"}, add...)},
		{"mdns", "UDP 5353: o celular acha o aparelho na lista do Spotify",
			[]string{"firewall-cmd", "--permanent", "--add-service=mdns"}},
	}
	if p.LAN != "" {
		rules = append(rules, Rule{"connect", connectWhat(p.LAN),
			[]string{"firewall-cmd", "--permanent", `--add-rich-rule=rule family="ipv4" source address="` + p.LAN + `" port port="1024-65535" protocol="tcp" accept`}})
	}
	return append(rules, Rule{"reload", "aplicar", []string{"firewall-cmd", "--reload"}})
}

// Quote renders a command for people to copy.
func connectWhat(lan string) string {
	return "TCP só da rede de casa (" + lan + "): o Soloist escolhe uma porta nova a cada início pro celular entregar a música"
}

func Quote(cmd []string) string {
	s := ""
	for i, a := range cmd {
		if i > 0 {
			s += " "
		}
		needs := a == ""
		for _, c := range a {
			if c == ' ' || c == '(' || c == ')' || c == '\'' || c == '"' {
				needs = true
			}
		}
		if needs {
			if eq := indexByte(a, '='); eq > 0 && eq < len(a)-1 {
				s += a[:eq+1] + `"` + a[eq+1:] + `"`
			} else {
				s += `"` + a + `"`
			}
		} else {
			s += a
		}
	}
	return s
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}
