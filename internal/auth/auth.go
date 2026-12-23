// Package auth protects /admin with a numeric password (typed with the TV remote).
//
// After 5 wrong tries from the same address the login locks for 1 minute, doubling on every new
// round of mistakes. A correct password returns an HttpOnly, SameSite=Strict session cookie that
// lasts until the process restarts or the person presses "Sair".
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"sync"
	"time"
)

// CookieName is the session cookie.
const CookieName = "playline_session"

const (
	maxTries   = 5
	firstLock  = time.Minute
	maxLock    = time.Hour
	sessionTTL = 30 * 24 * time.Hour
)

type attempt struct {
	fails       int
	rounds      int
	lockedUntil time.Time
	last        time.Time
}

// forgetAfter is how long a quiet address keeps its count of mistakes.
const forgetAfter = 2 * maxLock

// Guard checks passwords and keeps sessions in memory.
type Guard struct {
	mu       sync.Mutex
	password string
	now      func() time.Time
	tries    map[string]*attempt
	sessions map[string]time.Time
}

// New returns a Guard for password.
func New(password string) *Guard {
	return &Guard{password: password, now: time.Now, tries: map[string]*attempt{}, sessions: map[string]time.Time{}}
}

// Result of a login attempt.
type Result struct {
	OK         bool
	Token      string
	RetryAfter time.Duration // > 0 when locked
	TriesLeft  int
}

// Login checks a password from the client at addr.
func (g *Guard) Login(addr, password string) Result {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.sweep(now)
	a := g.tries[addr]
	if a == nil {
		a = &attempt{}
		g.tries[addr] = a
	}
	if now.Before(a.lockedUntil) {
		return Result{RetryAfter: a.lockedUntil.Sub(now)}
	}
	a.last = now
	if subtle.ConstantTimeCompare([]byte(password), []byte(g.password)) == 1 {
		delete(g.tries, addr)
		tok := randomToken()
		g.sessions[tok] = now.Add(sessionTTL)
		return Result{OK: true, Token: tok}
	}
	a.fails++
	if a.fails >= maxTries {
		lock := firstLock << a.rounds
		if lock > maxLock || lock <= 0 {
			lock = maxLock
		}
		a.rounds++
		a.fails = 0
		a.lockedUntil = now.Add(lock)
		return Result{RetryAfter: lock}
	}
	return Result{TriesLeft: maxTries - a.fails}
}

// sweep forgets expired sessions and addresses that have been quiet for a while, so the maps never
// grow without end. Called with g.mu held.
func (g *Guard) sweep(now time.Time) {
	for tok, exp := range g.sessions {
		if now.After(exp) {
			delete(g.sessions, tok)
		}
	}
	for addr, a := range g.tries {
		if now.After(a.lockedUntil) && now.Sub(a.last) > forgetAfter {
			delete(g.tries, addr)
		}
	}
}

// Valid reports whether token is a live session.
func (g *Guard) Valid(token string) bool {
	if token == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	exp, ok := g.sessions[token]
	if !ok {
		return false
	}
	if g.now().After(exp) {
		delete(g.sessions, token)
		return false
	}
	return true
}

// Logout ends a session.
func (g *Guard) Logout(token string) {
	g.mu.Lock()
	delete(g.sessions, token)
	g.mu.Unlock()
}

// Authorized reports whether the request carries a valid session cookie.
func (g *Guard) Authorized(r *http.Request) bool {
	c, err := r.Cookie(CookieName)
	return err == nil && g.Valid(c.Value)
}

// SetCookie writes the session cookie.
func SetCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds()),
	})
}

// ClearCookie removes the session cookie.
func ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}

// ClientAddr returns the request's IP without the port.
func ClientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
