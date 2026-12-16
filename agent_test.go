package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCycle(t *testing.T) {
	j := Job{Mode: "auto", Messages: []Entry{entry("Вы", "task")}}
	for i, reply := range []string{"fix", "issue\nCHANGES_REQUESTED", "patched", "APPROVED"} {
		who, p := prepare(j, nil)
		if i == 2 && !strings.Contains(p, "issue") {
			t.Fatal("missing review")
		}
		if (i%2 == 0) != (who == "Claude") {
			t.Fatal(who)
		}
		finish(&j, who, reply)
	}
	if j.State != "approved" {
		t.Fatal(j.State)
	}
}
func TestBounds(t *testing.T) {
	j := Job{Mode: "auto", Step: 9}
	finish(&j, "Codex", "CHANGES_REQUESTED")
	if j.State != "limit" {
		t.Fatal(j)
	}
	j.Step = 1
	finish(&j, "Codex", "not APPROVED")
	if j.State != "paused" || j.Step != 1 {
		t.Fatal(j)
	}
	for _, reply := range []string{"ok\n**APPROVED**", "ok\n`APPROVED`.", "ok\nApproved\n"} {
		j := Job{Mode: "auto", Step: 1}
		finish(&j, "Codex", reply)
		if j.State != "approved" {
			t.Fatal(reply, j.State)
		}
	}
}

// Воркер отвечает 409 (идёт вход в CLI): задача должна вернуться в очередь, а не упасть в ошибку.
func TestBusyRequeue(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "p")
	if e := os.Mkdir(base+"-claude", 0700); e != nil {
		t.Fatal(e)
	}
	l, e := net.Listen("unix", base+"-claude/worker.sock")
	if e != nil {
		t.Skip("unix sockets unavailable:", e)
	}
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "busy", 409) }))
	defer l.Close()
	s := open(filepath.Join(dir, "db"), map[string]string{"p": base})
	defer s.db.Close()
	if e := s.save(Job{ID: 1, Chat: 1, Project: "p", Mode: "claude", State: "queued", Messages: []Entry{entry("Вы", "x")}}); e != nil {
		t.Fatal(e)
	}
	if pause := s.runNext(); pause == 0 {
		t.Fatal("expected retry pause")
	}
	js, e := s.list("WHERE id=1")
	if e != nil || js[0].State != "queued" || js[0].Error != "" {
		t.Fatal(js, e)
	}
}

// Ошибка БД в обработчике даёт 500, а не завершение процесса.
func TestDBErrorIs500(t *testing.T) {
	t.Setenv("DOMAIN", "localhost")
	s := open(filepath.Join(t.TempDir(), "db"), map[string]string{"p": "/nonexistent"})
	h := s.handler(testAccess())
	key := []byte("12345678901234567890")
	b, _ := json.Marshal(map[string]string{"Password": "test-password-123", "Code": otp(key, time.Now().Unix()/30)})
	r := httptest.NewRequest("POST", "/session", strings.NewReader(string(b)))
	r.Header.Set("X-Duo", "1")
	r.Header.Set("Origin", "https://localhost")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if _, e := s.db.Exec("DROP TABLE jobs; DROP TABLE usage"); e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{"/state", "/usage"} {
		r = httptest.NewRequest("GET", path, nil)
		r.AddCookie(cookie)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 500 {
			t.Fatal(path, w.Code)
		}
	}
	if pause := s.runNext(); pause == 0 {
		t.Fatal("worker must back off on DB error")
	}
}
func TestRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	s := open(path, nil)
	s.save(Job{ID: 1, State: "running"})
	s.save(Job{ID: 2, State: "queued"})
	s.db.Close()
	s = open(path, nil)
	defer s.db.Close()
	jobs, e := s.list("ORDER BY id")
	if e != nil {
		t.Fatal(e)
	}
	if jobs[0].State != "paused" || jobs[1].State != "queued" {
		t.Fatal(jobs)
	}
	w := httptest.NewRecorder()
	s.handler(testAccess()).ServeHTTP(w, httptest.NewRequest("GET", "/state", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
func TestMissingCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	t.Setenv("PATH", t.TempDir())
	_, e := agent(&Meter{}, ctx, t.TempDir(), "Claude", "", false, func(string) {})
	if e == nil {
		t.Fatal("missing binary")
	}
}
func TestUsage(t *testing.T) {
	var m Meter
	m.read("Claude", []byte(`{"type":"result","usage":{"input_tokens":4,"cache_creation_input_tokens":3,"cache_read_input_tokens":5,"output_tokens":6}}`))
	if !m.Known || m.Input != 12 || m.Output != 6 || m.Cache != 5 {
		t.Fatal(m)
	}
	m.read("Codex", []byte(`{"type":"turn.completed","usage":{"input_tokens":12,"cached_input_tokens":5,"output_tokens":6}}`))
	if m.Input != 12 || m.Cache != 5 {
		t.Fatal(m)
	}
	if validModel.MatchString("--help") || !validModel.MatchString("sonnet[1m]") {
		t.Fatal("validation")
	}
}
