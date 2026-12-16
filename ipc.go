package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

var projectName = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,30}$")

// errBusy: воркер занят (вход в CLI, проверка статуса или другая операция). Запрос можно повторить.
var errBusy = errors.New("Воркер занят, повторите позже")

type Request struct {
	Project, Who, Op, Prompt, Model, Code, Value, Confirm string
	Edit                                                  bool
}
type Reply struct {
	Draft, Result, Error, Report, Link, Code, Value string
	OK, Busy                                        bool
	Meter                                           Meter
}

func call(ctx context.Context, base string, q Request, update func(string)) (Reply, error) {
	var out Reply
	switch q.Who {
	case "Claude", "Codex", "Git", "Test":
	default:
		return out, fmt.Errorf("unknown role")
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", base+"-"+strings.ToLower(q.Who)+"/worker.sock")
	}}
	b, _ := json.Marshal(q)
	req, _ := http.NewRequestWithContext(ctx, "POST", "http://worker/", bytes.NewReader(b))
	res, e := tr.RoundTrip(req)
	if e != nil {
		return out, e
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusConflict {
		return out, errBusy
	}
	if res.StatusCode != 200 {
		return out, fmt.Errorf("worker: %s", res.Status)
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 128<<20))
	for {
		out = Reply{}
		if e = dec.Decode(&out); e != nil {
			return out, e
		}
		if out.Error != "" {
			return out, fmt.Errorf("%s", out.Error)
		}
		if out.Draft == "" {
			return out, nil
		}
		if update != nil {
			update(out.Draft)
		}
	}
}
func remoteAgent(ctx context.Context, base, who, prompt string, edit bool, m *Meter, update func(string)) (string, string, bool, error) {
	res, e := call(ctx, base, Request{Op: "run", Who: who, Prompt: prompt, Edit: edit, Model: m.Model}, update)
	*m = res.Meter
	if e != nil || !res.OK || res.Result == "" {
		if e == nil {
			e = fmt.Errorf("Нет ответа")
		}
		return "", "", false, e
	}
	if edit && who == "Claude" && strings.Contains(","+os.Getenv("DUO_GO_TESTS")+",", ","+strings.TrimPrefix(base, "/ipc/")+",") {
		update("Запускаю тесты")
		test, err := call(ctx, base, Request{Who: "Test", Op: "test"}, nil)
		if err != nil {
			return res.Result, err.Error(), false, nil
		}
		return res.Result, test.Report, test.OK, nil
	}
	return res.Result, "", true, nil
}
func (s *Server) diff(w http.ResponseWriter, r *http.Request) {
	base := s.projects[r.URL.Query().Get("project")]
	if base == "" {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, e := call(ctx, base, Request{Who: "Git", Op: "diff"}, nil)
	if e != nil {
		http.Error(w, e.Error(), 502)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, res.Result)
}

var controlLock sync.Mutex

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	var q Request
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil || s.projects[q.Project] == "" {
		http.Error(w, "Неверный проект", 400)
		return
	}
	switch q.Who {
	case "Git":
		switch q.Op {
		case "status", "branch", "switch", "commit", "push", "pull", "clone", "key":
		default:
			http.Error(w, "Недоступно", 400)
			return
		}
	case "Claude", "Codex":
		switch q.Op {
		case "status", "login", "code", "cancel", "logout":
		default:
			http.Error(w, "Недоступно", 400)
			return
		}
	default:
		http.Error(w, "Недоступно", 400)
		return
	}
	if !controlLock.TryLock() {
		http.Error(w, "Операция уже выполняется", 409)
		return
	}
	defer controlLock.Unlock()
	if q.Op != "status" && q.Op != "key" {
		s.Lock()
		queued, e := s.list("WHERE json_extract(data,'$.State')='queued' LIMIT 1")
		if e != nil {
			s.Unlock()
			internal(w, "control", e)
			return
		}
		if s.active != 0 || len(queued) > 0 {
			s.Unlock()
			http.Error(w, "Дождитесь окончания задачи", 409)
			return
		}
		s.maintenance = true
		s.Unlock()
		defer func() { s.Lock(); s.maintenance = false; s.Unlock() }()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	v, e := call(ctx, s.projects[q.Project], q, nil)
	if errors.Is(e, errBusy) {
		http.Error(w, e.Error(), 409)
		return
	}
	if e != nil {
		http.Error(w, e.Error(), 502)
		return
	}
	json.NewEncoder(w).Encode(v)
}
func localPath(path string) string { return os.Getenv("DUO_TEST_PREFIX") + path }
func serveWorker() {
	role := os.Getenv("ROLE")
	dir := localPath("/work")
	socket := localPath("/run/duo/worker.sock")
	if os.Getenv("DUO_TEST_PREFIX") != "" {
		socket = localPath("/ipc/sandbox-" + strings.ToLower(role) + "/worker.sock")
	}
	os.Remove(socket)
	l, e := net.Listen("unix", socket)
	check(e)
	var gate sync.Mutex
	var flow LoginFlow
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q Request
		if !gate.TryLock() {
			http.Error(w, "busy", 409)
			return
		}
		defer gate.Unlock()
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q) != nil || q.Who != role || !validModel.MatchString(q.Model) {
			http.Error(w, "bad request", 400)
			return
		}
		if q.Op == "run" && (role == "Claude" || role == "Codex") && flow.busy() {
			// Идёт вход в CLI: сервер оставит задачу в очереди и повторит позже.
			http.Error(w, "login in progress", 409)
			return
		}
		enc := json.NewEncoder(w)
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
		defer cancel()
		var a Reply
		switch role {
		case "Git":
			a = gitAction(ctx, dir, q)
		case "Test":
			if q.Op == "test" {
				a.Report, a.OK = goCheck(ctx, dir)
			}
		case "Claude", "Codex":
			if q.Op != "run" {
				a = flow.handle(ctx, role, q)
			} else {
				a.Meter.Model = q.Model
				var err error
				var last time.Time
				a.Result, err = agent(&a.Meter, ctx, dir, role, q.Prompt, q.Edit, func(t string) {
					if t != "" && time.Since(last) > 180*time.Millisecond {
						last = time.Now()
						if enc.Encode(Reply{Draft: t}) != nil {
							cancel()
						}
						w.(http.Flusher).Flush()
					}
				})
				a.OK = err == nil
				if err != nil {
					a.Error = err.Error()
				}
			}
		}
		enc.Encode(a)
	})
	check(http.Serve(l, h))
}
