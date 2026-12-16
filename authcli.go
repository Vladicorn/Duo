package main

import (
	"context"
	"encoding/json"
	"github.com/creack/pty"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

type LoginFlow struct {
	sync.Mutex
	file   *os.File
	cancel context.CancelFunc
	state  Reply
}

func (f *LoginFlow) busy() bool { f.Lock(); defer f.Unlock(); return f.file != nil }

var esc = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
var webURL = regexp.MustCompile("https://[a-zA-Z0-9.:/_?&=%+#~-]+")
var device = regexp.MustCompile(`\b[A-Z0-9]{4,5}-[A-Z0-9]{4,5}\b`)
var authCode = regexp.MustCompile(`^[a-zA-Z0-9_.~#=+/%:-]{6,1000}$`)

func parseLink(role, buf string) Reply {
	text := esc.ReplaceAllString(buf, "")
	res := Reply{Busy: true}
	if role == "Codex" {
		res.Code = device.FindString(text)
	}
	for _, v := range webURL.FindAllString(text, -1) {
		u, e := url.Parse(v)
		if e != nil || u.User != nil {
			continue
		}
		if role == "Claude" && (u.Host == "claude.ai" || u.Host == "auth.claude.ai" || u.Host == "platform.claude.com" || u.Host == "console.anthropic.com" || u.Host == "claude.com") || role == "Codex" && (u.Host == "auth.openai.com" || u.Host == "chatgpt.com") {
			res.Link = v
			break
		}
	}
	return res
}
func (f *LoginFlow) handle(ctx context.Context, role string, q Request) Reply {
	f.Lock()
	defer f.Unlock()
	bin := strings.ToLower(role)
	if f.file != nil {
		switch q.Op {
		case "cancel":
			f.cancel()
		case "code":
			if role != "Claude" || !authCode.MatchString(q.Code) {
				return Reply{Error: "Проверьте формат одноразового кода"}
			}
			if _, e := f.file.WriteString(q.Code + "\r"); e != nil {
				return Reply{Error: "Вход завершён"}
			}
		}
		return f.state
	}
	if q.Op == "login" {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		args := []string{"auth", "login"}
		if role == "Codex" {
			args = []string{"login", "--device-auth"}
		}
		cmd := exec.CommandContext(cctx, bin, args...)
		cmd.Dir = os.Getenv("HOME")
		cmd.Env = append(os.Environ(), "NO_COLOR=1", "BROWSER=/bin/false", "TERM=xterm")
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		file, e := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: 4096})
		if e != nil {
			cancel()
			return Reply{Error: e.Error()}
		}
		f.file = file
		f.cancel = cancel
		f.state = Reply{Busy: true}
		go func() {
			defer cancel()
			buf := make([]byte, 8192)
			text := ""
			for {
				n, e := file.Read(buf)
				if n > 0 {
					text = tail(text+string(buf[:n]), 32768)
					state := parseLink(role, text)
					f.Lock()
					if state.Link != "" {
						f.state = state
					}
					f.Unlock()
				}
				if e != nil {
					break
				}
			}
			err := cmd.Wait()
			file.Close()
			f.Lock()
			defer f.Unlock()
			f.file = nil
			f.state = Reply{OK: err == nil}
			if err != nil {
				f.state.Result = "Вход отменён или не завершён. Проверьте статус."
			}
		}()
		return f.state
	}
	args := []string{"auth", "status"}
	if role == "Codex" {
		args = []string{"login", "status"}
	}
	if q.Op == "logout" {
		args = []string{"auth", "logout"}
		if role == "Codex" {
			args = []string{"logout"}
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Dir = os.Getenv("HOME")
	out, e := cmd.Output()
	ok := e == nil && q.Op != "logout"
	if ok && role == "Claude" {
		var v struct{ LoggedIn bool }
		ok = json.Unmarshal(out, &v) == nil && v.LoggedIn
	}
	return Reply{OK: ok, Result: f.state.Result}
}
