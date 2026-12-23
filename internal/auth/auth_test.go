package auth

import (
	"net/http/httptest"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func guard(pass string) (*Guard, *clock) {
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	g := New(pass)
	g.now = c.now
	return g, c
}

func TestQuietAddressesAndOldSessionsAreForgotten(t *testing.T) {
	g, c := guard("4321")
	g.Login("10.0.0.1", "0000")
	ok := g.Login("10.0.0.2", "4321")
	c.add(sessionTTL + forgetAfter + time.Minute)
	g.Login("10.0.0.3", "0000") // any login sweeps
	if _, kept := g.tries["10.0.0.1"]; kept {
		t.Fatal("quiet address kept")
	}
	if _, kept := g.sessions[ok.Token]; kept {
		t.Fatal("expired session kept")
	}
	if len(g.tries) != 1 {
		t.Fatalf("tries = %v", g.tries)
	}
}

func TestLockedAddressIsNotForgotten(t *testing.T) {
	g, c := guard("4321")
	for i := 0; i < maxTries; i++ {
		g.Login("10.0.0.1", "0000")
	}
	c.add(30 * time.Second)
	g.Login("10.0.0.2", "0000")
	if r := g.Login("10.0.0.1", "4321"); r.OK {
		t.Fatal("the lock must survive a sweep")
	}
}

func TestCorrectPasswordGivesSession(t *testing.T) {
	g, _ := guard("123456")
	r := g.Login("10.0.0.2", "123456")
	if !r.OK || r.Token == "" || !g.Valid(r.Token) {
		t.Fatalf("login failed: %+v", r)
	}
	g.Logout(r.Token)
	if g.Valid(r.Token) {
		t.Fatal("session still valid after logout")
	}
}

func TestLockAfterFiveMistakesAndDoubling(t *testing.T) {
	g, c := guard("123456")
	for i := 1; i <= 4; i++ {
		if r := g.Login("10.0.0.2", "000000"); r.OK || r.TriesLeft != 5-i {
			t.Fatalf("try %d: %+v", i, r)
		}
	}
	r := g.Login("10.0.0.2", "000000")
	if r.RetryAfter != time.Minute {
		t.Fatalf("expected a 1 min lock, got %+v", r)
	}
	if r := g.Login("10.0.0.2", "123456"); r.OK {
		t.Fatal("correct password accepted while locked")
	}
	if r := g.Login("10.0.0.3", "123456"); !r.OK {
		t.Fatal("another address should not be locked")
	}
	c.add(61 * time.Second)
	for i := 0; i < 4; i++ {
		g.Login("10.0.0.2", "000000")
	}
	if r := g.Login("10.0.0.2", "000000"); r.RetryAfter != 2*time.Minute {
		t.Fatalf("second round should lock for 2 min, got %+v", r)
	}
	c.add(121 * time.Second)
	if r := g.Login("10.0.0.2", "123456"); !r.OK {
		t.Fatal("correct password refused after the lock")
	}
}

func TestSessionExpires(t *testing.T) {
	g, c := guard("1234")
	r := g.Login("a", "1234")
	c.add(sessionTTL + time.Second)
	if g.Valid(r.Token) {
		t.Fatal("expired session still valid")
	}
}

func TestCookieFlags(t *testing.T) {
	w := httptest.NewRecorder()
	SetCookie(w, "tok")
	h := w.Header().Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "SameSite=Strict", "Path=/"} {
		if !contains(h, want) {
			t.Fatalf("cookie %q misses %s", h, want)
		}
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(w.Result().Cookies()[0])
	g, _ := guard("1234")
	if g.Authorized(req) {
		t.Fatal("unknown token authorized")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
