package main

import (
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"
)

const (
	maxFailures = 5
	observe     = 10 * time.Minute
	lockTime    = 15 * time.Minute
	maxClients  = 8192
)

type attempts struct {
	failures []time.Time
	until    time.Time
}
type loginGuard struct {
	mu        sync.Mutex
	clients   map[string]attempts
	nextSweep time.Time
}

// The only trusted reverse proxy is on the loopback interface.
// nginx must overwrite X-Real-IP. Never trust an appended forwarding chain.
func clientKey(r *http.Request) string {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	ip := peer.Addr().Unmap()
	if ip.IsLoopback() || os.Getenv("TRUST_NGINX") == "1" {
		if real, err := netip.ParseAddr(r.Header.Get("X-Real-IP")); err == nil {
			ip = real.Unmap()
		}
	}
	if ip.Is6() {
		return netip.PrefixFrom(ip.WithZone(""), 64).Masked().String()
	}
	return ip.String()
}
func (g *loginGuard) validate(w http.ResponseWriter, r *http.Request, now time.Time, verify func(string, string) bool) bool {
	key := clientKey(r)
	user, pwd, ok := r.BasicAuth()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.clients == nil {
		g.clients = make(map[string]attempts)
	}
	if !now.Before(g.nextSweep) {
		for k, a := range g.clients {
			if !now.Before(a.until) && (len(a.failures) == 0 || now.Sub(a.failures[len(a.failures)-1]) >= observe) {
				delete(g.clients, k)
			}
		}
		g.nextSweep = now.Add(time.Minute)
	}
	a, exists := g.clients[key]
	if !a.until.IsZero() && !now.Before(a.until) {
		delete(g.clients, key)
		a = attempts{}
	}
	if !now.Before(a.until) && r.Header.Get("Authorization") != "" {
		if !exists && len(g.clients) >= maxClients {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Повторите вход через минуту", 429)
			return false
		}
		if ok && verify(user, pwd) {
			delete(g.clients, key)
			return true
		}
		for len(a.failures) > 0 && now.Sub(a.failures[0]) >= observe {
			a.failures = a.failures[1:]
		}
		a.failures = append(a.failures, now)
		if len(a.failures) >= maxFailures {
			a.until = now.Add(lockTime)
			a.failures = nil
		}
		g.clients[key] = a
	}
	if now.Before(a.until) {
		seconds := int((a.until.Sub(now) + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		http.Error(w, "Слишком много попыток входа. Повторите через "+strconv.Itoa(seconds)+" с.", 429)
		return false
	}

	http.Error(w, "Войдите в Duo", 401)
	return false
}
