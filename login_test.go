package main

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLoginLimit(t *testing.T) {
	var g loginGuard
	now := time.Unix(100000, 0)
	req := func(ip, pw string, expected int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/state", nil)
		r.RemoteAddr = "127.0.0.1:2000"
		r.Header.Set("X-Real-IP", ip)
		if pw != "" {
			r.SetBasicAuth("duo", pw)
		}
		w := httptest.NewRecorder()
		allowed := g.validate(w, r, now, func(u, p string) bool { return p == "right" })
		if allowed != (expected == 200) || w.Code != expected {
			t.Fatalf("%v %v", w.Code, allowed)
		}
		if expected == 429 && w.Header().Get("Retry-After") == "" {
			t.Fatal("missing delay")
		}
	}
	ip := "192.0.2.1"
	for range 10 {
		req(ip, "", 401)
	}
	for range 4 {
		req(ip, "bad", 401)
	}
	req(ip, "right", 200)
	for range 4 {
		req(ip, "bad", 401)
	}
	now = now.Add(observe)
	for range 4 {
		req(ip, "bad", 401)
	}
	req(ip, "bad", 429)
	req("192.0.2.2", "right", 200)
	now = now.Add(lockTime - time.Second)
	req(ip, "right", 429)
	now = now.Add(time.Second)
	req(ip, "right", 200)
}
func TestProxy(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.0.2.1:443"
	r.Header.Set("X-Real-IP", "203.0.113.1")
	r.Header.Set("X-Forwarded-For", "203.0.113.2")
	if clientKey(r) != "192.0.2.1" {
		t.Fatal(clientKey(r))
	}
	r.RemoteAddr = "[::1]:8000"
	for i := 1; i < 10; i++ {
		r.Header.Set("X-Real-IP", fmt.Sprintf("2001:db8::%d", i))
		if clientKey(r) != "2001:db8::/64" {
			t.Fatal(clientKey(r))
		}
	}
}
