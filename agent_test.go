package main

import (
	"context"
	"net/http/httptest"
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
}
func TestRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	s := open(path, nil)
	s.save(Job{ID: 1, State: "running"})
	s.save(Job{ID: 2, State: "queued"})
	s.db.Close()
	s = open(path, nil)
	defer s.db.Close()
	jobs := s.list("ORDER BY id")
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
