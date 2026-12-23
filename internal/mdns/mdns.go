// Package mdns repeats the Soloist's Spotify Connect announcement on the home network.
//
// On a PC with VPNs the Soloist may announce itself on the VPN (the "default" network) and the
// phone never finds it. This relay listens for that announcement on the PC and repeats it on the
// home network interface (Wi-Fi/Ethernet), where the phone and the TV are.
package mdns

import (
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync"
	"time"
)

// Service is the Spotify Connect DNS-SD service type.
const Service = "_spotify-connect._tcp.local"

var group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// ---- DNS message encoding -----------------------------------------------------------------

func encodeName(name string) []byte {
	var b []byte
	for _, p := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		b = append(b, byte(len(p)))
		b = append(b, p...)
	}
	return append(b, 0)
}

func readName(buf []byte, off int) (string, int) {
	var labels []string
	jumped, end := false, off
	for guard := 0; guard < 128 && off < len(buf); guard++ {
		l := int(buf[off])
		if l == 0 {
			off++
			break
		}
		if l&0xc0 == 0xc0 {
			if off+1 >= len(buf) {
				break
			}
			if !jumped {
				end = off + 2
			}
			off = (l&0x3f)<<8 | int(buf[off+1])
			jumped = true
			continue
		}
		if off+1+l > len(buf) {
			break
		}
		labels = append(labels, string(buf[off+1:off+1+l]))
		off += 1 + l
	}
	if jumped {
		return strings.Join(labels, "."), end
	}
	return strings.Join(labels, "."), off
}

// Question is one DNS question.
type Question struct {
	Name   string
	Type   uint16
	QClass uint16
}

// Record is the subset of DNS records the relay understands.
type Record struct {
	Name   string
	Type   uint16
	Port   uint16   // SRV
	Target string   // SRV
	TXT    []string // TXT
	PTR    string   // PTR
}

// Message is a parsed mDNS packet.
type Message struct {
	Response  bool
	Questions []Question
	Records   []Record
}

// Parse reads an mDNS packet.
func Parse(buf []byte) (m Message, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("pacote mDNS inválido")
		}
	}()
	if len(buf) < 12 {
		return m, errors.New("curto demais")
	}
	m.Response = binary.BigEndian.Uint16(buf[2:])&0x8000 != 0
	qd := int(binary.BigEndian.Uint16(buf[4:]))
	n := int(binary.BigEndian.Uint16(buf[6:])) + int(binary.BigEndian.Uint16(buf[8:])) + int(binary.BigEndian.Uint16(buf[10:]))
	off := 12
	for i := 0; i < qd; i++ {
		name, next := readName(buf, off)
		m.Questions = append(m.Questions, Question{Name: name, Type: binary.BigEndian.Uint16(buf[next:]), QClass: binary.BigEndian.Uint16(buf[next+2:])})
		off = next + 4
	}
	for i := 0; i < n && off < len(buf); i++ {
		name, next := readName(buf, off)
		typ := binary.BigEndian.Uint16(buf[next:])
		l := int(binary.BigEndian.Uint16(buf[next+8:]))
		start := next + 10
		r := Record{Name: name, Type: typ}
		switch typ {
		case 33:
			r.Port = binary.BigEndian.Uint16(buf[start+4:])
			r.Target, _ = readName(buf, start+6)
		case 16:
			for p := start; p < start+l; {
				tl := int(buf[p])
				r.TXT = append(r.TXT, string(buf[p+1:p+1+tl]))
				p += 1 + tl
			}
		case 12:
			r.PTR, _ = readName(buf, start)
		}
		m.Records = append(m.Records, r)
		off = start + l
	}
	return m, nil
}

func record(name string, typ uint16, ttl uint32, data []byte, cacheFlush bool) []byte {
	h := make([]byte, 10)
	binary.BigEndian.PutUint16(h, typ)
	class := uint16(1)
	if cacheFlush {
		class = 0x8001
	}
	binary.BigEndian.PutUint16(h[2:], class)
	binary.BigEndian.PutUint32(h[4:], ttl)
	binary.BigEndian.PutUint16(h[8:], uint16(len(data)))
	return append(append(encodeName(name), h...), data...)
}

// Query builds a PTR question for name.
func Query(name string) []byte {
	return append(append([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}, encodeName(name)...), 0, 12, 0, 1)
}

// Answer builds the announcement of instance name -> host:port at ip.
func Answer(id uint16, ttl uint32, name, host string, ip net.IP, port uint16, txt []string) []byte {
	inst := name + "." + Service
	srv := make([]byte, 6)
	binary.BigEndian.PutUint16(srv[4:], port)
	var txtData []byte
	for _, t := range txt {
		txtData = append(txtData, byte(len(t)))
		txtData = append(txtData, t...)
	}
	recs := [][]byte{
		record(Service, 12, ttl, encodeName(inst), false),
		record(inst, 33, ttl, append(srv, encodeName(host)...), true),
		record(inst, 16, ttl, txtData, true),
		record(host, 1, ttl, ip.To4(), true),
	}
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr, id)
	binary.BigEndian.PutUint16(hdr[2:], 0x8400)
	binary.BigEndian.PutUint16(hdr[6:], uint16(len(recs)))
	for _, r := range recs {
		hdr = append(hdr, r...)
	}
	return hdr
}

// ---- relay ----------------------------------------------------------------------------------

// Relay repeats the announcement of Name on the interface that has IP.
type Relay struct {
	Name string
	IP   net.IP
	Log  func(format string, args ...any)

	mu       sync.Mutex
	port     uint16
	txt      []string
	sock     *net.UDPConn // home network: answers and announces
	probe    *net.UDPConn // default network: looks for the Soloist's own announcement
	host     string
	instance string
	done     chan struct{}
}

// Start opens the sockets and runs until Stop.
func Start(name string, ip net.IP, log func(string, ...any)) (*Relay, error) {
	if log == nil {
		log = func(string, ...any) {}
	}
	ifi, err := interfaceFor(ip)
	if err != nil {
		return nil, err
	}
	sock, err := net.ListenMulticastUDP("udp4", ifi, group)
	if err != nil {
		return nil, err
	}
	setTTL(sock, 255)
	probe, err := net.ListenMulticastUDP("udp4", nil, group)
	if err != nil {
		sock.Close()
		return nil, err
	}
	r := &Relay{Name: name, IP: ip.To4(), Log: log, sock: sock, probe: probe, done: make(chan struct{}),
		host:     "playline-" + strings.ReplaceAll(ip.String(), ".", "-") + ".local",
		instance: strings.ToLower(name + "." + Service)}
	go r.readLoop(sock, true)
	go r.readLoop(probe, false)
	go r.timers()
	return r, nil
}

func interfaceFor(ip net.IP) (*net.Interface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for i := range ifs {
		addrs, _ := ifs[i].Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return &ifs[i], nil
			}
		}
	}
	return nil, errors.New("nenhuma placa de rede com o IP " + ip.String())
}

func (r *Relay) timers() {
	probe := time.NewTicker(5 * time.Second)
	announce := time.NewTicker(30 * time.Second)
	defer probe.Stop()
	defer announce.Stop()
	r.probe.WriteToUDP(Query(Service), group)
	for {
		select {
		case <-r.done:
			return
		case <-probe.C:
			r.probe.WriteToUDP(Query(Service), group)
		case <-announce.C:
			r.announce(120)
		}
	}
}

func (r *Relay) readLoop(c *net.UDPConn, home bool) {
	buf := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-r.done:
				return
			default:
				continue
			}
		}
		m, err := Parse(buf[:n])
		if err != nil {
			continue
		}
		if m.Response {
			r.learn(m)
			continue
		}
		if home {
			r.reply(m, buf[:n], from)
		}
	}
}

// learn keeps the port and TXT of the Soloist's own announcement (not ours).
func (r *Relay) learn(m Message) {
	var srv *Record
	for i := range m.Records {
		rec := &m.Records[i]
		if rec.Type == 33 && strings.ToLower(rec.Name) == r.instance && !strings.EqualFold(rec.Target, r.host) {
			srv = rec
		}
	}
	if srv == nil {
		return
	}
	txt := []string{"VERSION=1.0", "CPath=/"}
	for _, rec := range m.Records {
		if rec.Type == 16 && strings.ToLower(rec.Name) == r.instance && len(rec.TXT) > 0 {
			txt = rec.TXT
		}
	}
	r.mu.Lock()
	changed := r.port != srv.Port
	r.port, r.txt = srv.Port, txt
	r.mu.Unlock()
	if changed {
		r.Log("mDNS: Soloist encontrado na porta %d, anunciando em %s", srv.Port, r.IP)
		r.announce(120)
	}
}

func (r *Relay) reply(m Message, raw []byte, from *net.UDPAddr) {
	r.mu.Lock()
	port, txt := r.port, r.txt
	r.mu.Unlock()
	if port == 0 {
		return
	}
	hit, unicast := false, from.Port != 5353
	for _, q := range m.Questions {
		n := strings.ToLower(q.Name)
		if n == strings.ToLower(Service) || n == r.instance || n == strings.ToLower(r.host) || n == "_services._dns-sd._udp.local" {
			hit = true
			if q.QClass&0x8000 != 0 {
				unicast = true
			}
		}
	}
	if !hit {
		return
	}
	if unicast {
		id := uint16(0)
		if from.Port != 5353 {
			id = binary.BigEndian.Uint16(raw)
		}
		r.sock.WriteToUDP(Answer(id, 10, r.Name, r.host, r.IP, port, txt), from)
	}
	if from.Port == 5353 {
		r.sock.WriteToUDP(Answer(0, 120, r.Name, r.host, r.IP, port, txt), group)
	}
}

func (r *Relay) announce(ttl uint32) {
	r.mu.Lock()
	port, txt := r.port, r.txt
	r.mu.Unlock()
	if port != 0 {
		r.sock.WriteToUDP(Answer(0, ttl, r.Name, r.host, r.IP, port, txt), group)
	}
}

// Reset forgets the Soloist's port (after it restarts).
func (r *Relay) Reset() {
	r.mu.Lock()
	r.port = 0
	r.mu.Unlock()
}

// Stop says goodbye (TTL 0) and closes the sockets.
func (r *Relay) Stop() {
	select {
	case <-r.done:
		return
	default:
	}
	r.announce(0)
	close(r.done)
	r.sock.Close()
	r.probe.Close()
}
