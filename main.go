package main

import (
	"context"

	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"

	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed dist
var assets embed.FS

type Entry struct {
	*Meter
	Author, Text string
	At           int64
}
type Job struct {
	ClaudeModel, CodexModel     string
	TestsFailed                 bool
	ID, Chat                    int64
	Project, Mode, State, Error string
	Messages                    []Entry
	Step                        int
}
type Server struct {
	maintenance bool
	sync.Mutex
	db       *sql.DB
	projects map[string]string
	cancel   context.CancelFunc
	active   int64
	draft    string
	rev      uint64
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func open(path string, projects map[string]string) *Server {
	db, e := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000&_cache_size=-2048")
	check(e)
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`CREATE TABLE IF NOT EXISTS usage(at INTEGER,chat INTEGER,who TEXT,model TEXT,inp INTEGER,outp INTEGER,cache INTEGER);
 CREATE INDEX IF NOT EXISTS bychat ON usage(chat);
 CREATE INDEX IF NOT EXISTS bydate ON usage(at);
 CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY, data TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS bystate ON jobs(json_extract(data,'$.State'));
 CREATE INDEX IF NOT EXISTS thread ON jobs(json_extract(data,'$.Chat'));
 UPDATE jobs SET data=json_set(data,'$.State','paused','$.Error','Процесс прерван. Проверьте diff перед продолжением.') WHERE json_extract(data,'$.State')='running'`)
	check(e)
	return &Server{db: db, projects: projects}
}
func (s *Server) list(where string, args ...any) []Job {
	rows, e := s.db.Query("SELECT data FROM jobs "+where, args...)
	check(e)
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		var b []byte
		var j Job
		check(rows.Scan(&b))
		check(json.Unmarshal(b, &j))
		out = append(out, j)
	}
	check(rows.Err())
	return out
}
func (s *Server) save(j Job) {
	b, e := json.Marshal(j)
	check(e)
	_, e = s.db.Exec("INSERT OR REPLACE INTO jobs VALUES(?,?)", j.ID, string(b))
	check(e)
	s.rev++
}
func entry(a, t string) Entry { return Entry{nil, a, t, time.Now().Unix()} }
func (s *Server) action(a struct {
	Action, Project, Mode, Text, ClaudeModel, CodexModel string
	ID, Chat                                             int64
}) error {
	s.Lock()
	defer s.Unlock()
	bad := fmt.Errorf("Проверьте проект, режим и состояние диалога")
	if !validModel.MatchString(a.ClaudeModel) || !validModel.MatchString(a.CodexModel) {
		return fmt.Errorf("Недопустимый ID модели")
	}
	if a.Action == "send" {
		if s.projects[a.Project] == "" || strings.TrimSpace(a.Text) == "" || len(a.Text) > 24000 {
			return bad
		}
		switch a.Mode {
		case "auto", "plan", "claude", "codex":
		default:
			return bad
		}
		var id int64
		check(s.db.QueryRow("SELECT coalesce(max(id),0)+1 FROM jobs").Scan(&id))
		if a.Chat == 0 {
			a.Chat = id
		} else {
			js := s.list("WHERE id=?", a.Chat)
			if len(js) != 1 || js[0].Project != a.Project || js[0].Chat != a.Chat {
				return bad
			}
			last := s.list("WHERE json_extract(data,'$.Chat')=? ORDER BY id DESC LIMIT 1", a.Chat)[0]
			if last.State == "running" || last.State == "queued" {
				return fmt.Errorf("Сначала остановите текущий запрос")
			}
			if last.State == "paused" || last.State == "error" {
				last.State = "closed"
				s.save(last)
			}
		}
		s.save(Job{ClaudeModel: a.ClaudeModel, CodexModel: a.CodexModel, ID: id, Chat: a.Chat, Project: a.Project, Mode: a.Mode, State: "queued", Messages: []Entry{entry("Вы", a.Text)}})
		return nil
	}
	js := s.list("WHERE id=?", a.ID)
	if len(js) != 1 {
		return bad
	}
	j := js[0]
	switch {
	case a.Action == "stop" && (j.State == "running" || j.State == "queued"):
		if s.active == j.ID {
			s.cancel()
		}
		j.State = "paused"
	case a.Action == "resume" && (j.State == "paused" || j.State == "error") && s.active != j.ID:
		j.State = "queued"
		j.Error = ""
		j.ClaudeModel = a.ClaudeModel
		j.CodexModel = a.CodexModel
	default:
		return bad
	}
	s.save(j)
	return nil
}
func (s *Server) worker() {
	for {
		s.Lock()
		if s.maintenance {
			s.Unlock()
			time.Sleep(400 * time.Millisecond)
			continue
		}
		js := s.list("WHERE json_extract(data,'$.State') IN ('running','queued') ORDER BY id LIMIT 1")
		if len(js) == 0 {
			s.Unlock()
			time.Sleep(400 * time.Millisecond)
			continue
		}
		j := js[0]
		dir := s.projects[j.Project]
		if dir == "" {
			j.State = "error"
			j.Error = "Проект отсутствует в конфигурации"
			s.save(j)
			s.Unlock()
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		s.active = j.ID
		s.cancel = cancel
		j.State = "running"
		s.save(j)
		past := s.list("WHERE json_extract(data,'$.Chat')=? AND id<? ORDER BY id DESC LIMIT 6", j.Chat, j.ID)
		s.Unlock()
		who, prompt := prepare(j, past)
		model := j.ClaudeModel
		if who == "Codex" {
			model = j.CodexModel
		}
		meter := &Meter{Model: model}
		result, report, ok, err := remoteAgent(ctx, dir, who, prompt, j.Mode == "auto", meter, func(t string) { s.Lock(); s.draft = t; s.rev++; s.Unlock() })
		cancel()
		s.Lock()
		if meter.Known {
			_, e := s.db.Exec("INSERT INTO usage VALUES(?,?,?,?,?,?,?)", time.Now().Unix(), j.Chat, who, meter.Model, meter.Input, meter.Output, meter.Cache)
			check(e)
		}
		s.active = 0
		s.draft = ""
		s.rev++
		if s.list("WHERE id=?", j.ID)[0].State == "running" {
			if err != nil {
				j.State = "error"
				j.Error = err.Error()
			} else {
				finish(&j, who, result)
				j.Messages[len(j.Messages)-1].Meter = meter
				if report != "" {
					j.Messages = append(j.Messages, entry("Go", report))
					j.TestsFailed = !ok
				}
				if j.State == "approved" && j.TestsFailed {
					j.State = "limit"
					j.Error = "Codex одобрил, но тесты не прошли"
				}
			}
			s.save(j)
		}
		s.Unlock()
	}
}
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	var last uint64 = ^uint64(0)
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for i := 0; ; i++ {
		s.Lock()
		rev := s.rev
		s.Unlock()
		if rev != last || i%30 == 0 {
			last = rev
			if _, e := fmt.Fprintf(w, "data: %d\n\n", rev); e != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *Server) handler(pass string) http.Handler {
	mux := http.NewServeMux()
	sub, e := fs.Sub(assets, "dist")
	check(e)
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	mux.HandleFunc("GET /usage", s.usage)
	mux.HandleFunc("GET /events", s.events)
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		projects := []string{}
		for k := range s.projects {
			projects = append(projects, k)
		}
		data := map[string]any{"projects": projects, "jobs": s.list("ORDER BY id DESC LIMIT 100"), "active": s.active, "draft": s.draft}
		s.Unlock()
		json.NewEncoder(w).Encode(data)
	})
	mux.HandleFunc("POST /action", func(w http.ResponseWriter, r *http.Request) {
		var a struct {
			Action, Project, Mode, Text, ClaudeModel, CodexModel string
			ID, Chat                                             int64
		}
		if r.Header.Get("X-Duo") != "1" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 100000)).Decode(&a) != nil {
			http.Error(w, "Некорректный запрос", 400)
			return
		}
		if e := s.action(a); e != nil {
			http.Error(w, e.Error(), 409)
			return
		}
	})
	mux.HandleFunc("GET /diff", s.diff)
	mux.HandleFunc("POST /control", s.control)
	return secure(s.db, pass, mux)
}
func main() {
	syscall.Umask(0077)
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "init":
			setup()
			return
		case "worker":
			serveWorker()
			return
		case "snapshot":
			snapshot()
			return
		default:
			log.Fatal("unknown command")
		}
	}
	projects := map[string]string{}
	for _, name := range strings.Split(os.Getenv("PROJECTS"), ",") {
		if !projectName.MatchString(name) {
			log.Fatal("invalid project")
		}
		projects[name] = localPath("/ipc/") + name
	}
	b, e := os.ReadFile("access.json")
	check(e)
	lock, e := os.OpenFile("duo.lock", os.O_CREATE|os.O_RDWR, 0600)
	check(e)
	defer lock.Close()
	check(syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	server := open("duo.db", projects)
	h := server.handler(string(b))
	go server.worker()
	log.Println("Duo 2.0 :8090")
	check((&http.Server{Addr: os.Getenv("DUO_LISTEN_HOST") + ":8090", Handler: h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}).ListenAndServe())
}
