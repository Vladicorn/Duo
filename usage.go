package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

var validModel = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9._:/+\[\]-]{0,99})?$`)

type Meter struct {
	Model                string
	Input, Output, Cache int64
	Known                bool
}

func (m *Meter) read(who string, b []byte) {
	var v struct {
		Type, Model string
		Usage       *struct {
			In     int64 `json:"input_tokens"`
			Out    int64 `json:"output_tokens"`
			Read   int64 `json:"cache_read_input_tokens"`
			Write  int64 `json:"cache_creation_input_tokens"`
			Cached int64 `json:"cached_input_tokens"`
		}
	}
	if json.Unmarshal(b, &v) != nil {
		return
	}
	if v.Model != "" {
		m.Model = v.Model
	}
	u := v.Usage
	if u == nil || (v.Type != "result" && v.Type != "turn.completed") {
		return
	}
	m.Known = true
	m.Input = u.In
	m.Output = u.Out
	m.Cache = u.Cached
	if who == "Claude" {
		m.Input += u.Read + u.Write
		m.Cache = u.Read
	}
}
func (s *Server) usage(w http.ResponseWriter, r *http.Request) {
	chat, _ := strconv.ParseInt(r.URL.Query().Get("chat"), 10, 64)
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if since < 1 {
		since = time.Now().Add(-24 * time.Hour).Unix()
	}
	rows, e := s.db.Query(`SELECT who,model,sum(inp),sum(outp),sum(cache),count(*) FROM usage WHERE (chat=? AND ?>0) OR (?=0 AND at>=?) GROUP BY who,model ORDER BY who,model`, chat, chat, chat, since)
	if e != nil {
		internal(w, "usage", e)
		return
	}
	defer rows.Close()
	type row struct {
		Who, Model                  string
		Input, Output, Cache, Calls int64
	}
	out := []row{}
	for rows.Next() {
		var v row
		if e = rows.Scan(&v.Who, &v.Model, &v.Input, &v.Output, &v.Cache, &v.Calls); e != nil {
			internal(w, "usage", e)
			return
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		internal(w, "usage", e)
		return
	}
	json.NewEncoder(w).Encode(out)
}
