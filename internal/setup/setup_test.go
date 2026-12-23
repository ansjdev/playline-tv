package setup

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

func term(input string, secrets ...string) (Terminal, *bytes.Buffer) {
	var out bytes.Buffer
	i := 0
	return Terminal{
		In:  bufio.NewReader(strings.NewReader(input)),
		Out: &out,
		ReadSecret: func() (string, error) {
			s := secrets[i]
			i++
			return s, nil
		},
	}, &out
}

func TestAskDefaults(t *testing.T) {
	tm, out := term("\n\n", "abc123key")
	a, err := Ask(tm)
	if err != nil {
		t.Fatal(err)
	}
	if a.Key != "abc123key" || a.Password != "" || a.DeviceName != "Playline" {
		t.Fatalf("%+v", a)
	}
	if strings.Contains(out.String(), "abc123key") {
		t.Fatal("the key was echoed")
	}
}

func TestAskRetriesBadAnswers(t *testing.T) {
	tm, out := term("12ab\n123\n4321\nSala\n", "", "has space", "okkey")
	a, err := Ask(tm)
	if err != nil {
		t.Fatal(err)
	}
	if a.Key != "okkey" || a.Password != "4321" || a.DeviceName != "Sala" {
		t.Fatalf("%+v", a)
	}
	if strings.Count(out.String(), "Use só números") != 2 {
		t.Fatalf("expected 2 password retries:\n%s", out.String())
	}
	if v := a.Values(); v["ADMIN_PASSWORD"] != "4321" || v["DEVICE_NAME"] != "Sala" {
		t.Fatalf("%v", v)
	}
}

func TestYesNo(t *testing.T) {
	for in, want := range map[string]bool{"\n": true, "s\n": true, "n\n": false, "nao\n": false} {
		tm, _ := term(in)
		if got, _ := YesNo(tm, "?"); got != want {
			t.Errorf("%q: got %v", in, got)
		}
	}
}

func TestAskKeyOnly(t *testing.T) {
	tm, out := term("", "", "  thekey  ")
	k, err := AskKey(tm)
	if err != nil {
		t.Fatal(err)
	}
	if k != "thekey" {
		t.Fatalf("got %q", k)
	}
	if strings.Contains(out.String(), "thekey") || !strings.Contains(out.String(), "obrigatória") {
		t.Fatalf("output: %s", out.String())
	}
}
