package mdns

import (
	"net"
	"testing"
)

func TestAnswerRoundTrip(t *testing.T) {
	ip := net.IPv4(192, 168, 0, 43)
	pkt := Answer(7, 120, "Playline", "playline-192-168-0-43.local", ip, 41234, []string{"VERSION=1.0", "CPath=/zc"})
	m, err := Parse(pkt)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Response || len(m.Records) != 4 {
		t.Fatalf("parsed %+v", m)
	}
	var srv, txt, ptr *Record
	for i := range m.Records {
		switch m.Records[i].Type {
		case 33:
			srv = &m.Records[i]
		case 16:
			txt = &m.Records[i]
		case 12:
			ptr = &m.Records[i]
		}
	}
	if srv == nil || srv.Port != 41234 || srv.Target != "playline-192-168-0-43.local" || srv.Name != "Playline."+Service {
		t.Fatalf("srv %+v", srv)
	}
	if txt == nil || len(txt.TXT) != 2 || txt.TXT[1] != "CPath=/zc" {
		t.Fatalf("txt %+v", txt)
	}
	if ptr == nil || ptr.PTR != "Playline."+Service {
		t.Fatalf("ptr %+v", ptr)
	}
}

func TestQueryParses(t *testing.T) {
	m, err := Parse(Query(Service))
	if err != nil || m.Response || len(m.Questions) != 1 || m.Questions[0].Name != Service || m.Questions[0].Type != 12 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestGarbageDoesNotPanic(t *testing.T) {
	for _, b := range [][]byte{nil, {1, 2, 3}, {0, 0, 0x84, 0, 0, 9, 0, 9, 0, 0, 0, 0, 0xc0, 0xff}} {
		Parse(b)
	}
}

func TestLearnIgnoresOwnAnnouncement(t *testing.T) {
	r := &Relay{Name: "Playline", IP: net.IPv4(10, 0, 0, 2).To4(), Log: t.Logf, host: "playline-10-0-0-2.local", instance: "playline." + Service}
	own, _ := Parse(Answer(0, 120, "Playline", "playline-10-0-0-2.local", r.IP, 1111, nil))
	r.learn(own)
	if r.port != 0 {
		t.Fatal("learned our own announcement")
	}
}
