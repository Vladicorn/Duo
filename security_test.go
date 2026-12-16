package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testAccess() string {
	salt := make([]byte, 16)
	b, _ := json.Marshal(Access{salt, hashPass("test-password-123", salt), []byte("12345678901234567890")})
	return string(b)
}
func TestSession(t *testing.T) {
	t.Setenv("DOMAIN", "localhost")
	s := open(filepath.Join(t.TempDir(), "test.db"), nil)
	defer s.db.Close()
	h := s.handler(testAccess())
	key := []byte("12345678901234567890")
	if otp(key, 1) != "287082" {
		t.Fatal("RFC 6238")
	}
	b, _ := json.Marshal(map[string]string{"Password": "test-password-123", "Code": otp(key, time.Now().Unix()/30)})
	for _, status := range []int{204, 401} {
		r := httptest.NewRequest("POST", "/session", strings.NewReader(string(b)))
		r.Header.Set("X-Duo", "1")
		r.Header.Set("Origin", "https://localhost")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(w.Code)
		}
		if status == 204 {
			r = httptest.NewRequest("GET", "/state", nil)
			r.AddCookie(w.Result().Cookies()[0])
			w = httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
		}
	}
}
func TestGit(t *testing.T) {
	d := t.TempDir()
	if err := exec.Command("/usr/bin/git", "init", "-q", d).Run(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "README"), []byte("hello"), 0600)
	for _, q := range []Request{{Op: "commit", Value: "hello", Confirm: "COMMIT"}, {Op: "branch", Value: "feature"}, {Op: "diff"}} {
		if a := gitAction(context.Background(), d, q); !a.OK {
			t.Fatal(a)
		}
	}
	if gitAction(context.Background(), d, Request{Op: "push"}).OK {
		t.Fatal("unconfirmed push")
	}
}
func TestLink(t *testing.T) {
	if parseLink("Codex", "https://auth.openai.com/codex/device ABCD-1234").Code != "ABCD-1234" || parseLink("Claude", "https://example.org/").Link != "" {
		t.Fail()
	}
}

func TestDeviceFlow(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("PATH", d)
	if err := os.WriteFile(filepath.Join(d, "claude"), []byte("#!/bin/sh\nif [ \"$2\" = login ];then echo https://claude.ai/oauth/authorize?test=yes;read line;[ \"$line\" = pass123 ];else echo '{\"loggedIn\":true}';fi\n"), 0700); err != nil {
		t.Fatal(err)
	}
	f := &LoginFlow{}
	call := func(op string) Reply {
		return f.handle(context.Background(), "Claude", Request{Op: op, Code: "pass123"})
	}
	if v := call("login"); !v.Busy {
		t.Fatal(v.Error)
	}
	defer call("cancel")
	deadline := time.Now().Add(3 * time.Second)
	for call("status").Link == "" {
		if time.Now().After(deadline) {
			t.Fatal("missing URL")
		}
		time.Sleep(time.Millisecond * 20)
	}
	call("code")
	for f.busy() {
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r := call("status"); !r.OK || r.Result != "" {
		t.Fatal(r)
	}
}
func TestMigration(t *testing.T) {
	t.Chdir(t.TempDir())
	db := open("old.db", nil)
	db.save(Job{ID: 1, Chat: 1, State: "queued"})
	db.db.Close()
	snapshot()
	dst := open("duo.db", nil)
	defer dst.db.Close()
	if js, e := dst.list(""); e != nil || js[0].State != "paused" {
		t.Fatal("queued job launched after migration")
	}
}
