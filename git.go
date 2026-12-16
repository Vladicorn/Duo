package main

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var originRE = regexp.MustCompile(`^(https://(github\.com|gitlab\.com)/|git@(github\.com|gitlab\.com):)[A-Za-z0-9_-][A-Za-z0-9_./-]{1,180}$`)
var branchRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func gitAction(ctx context.Context, dir string, q Request) Reply {
	ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) {
		c := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "protocol.file.allow=never", "-c", "http.followRedirects=false", "-c", "user.name=Duo", "-c", "user.email=duo@localhost"}, args...)...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -i /home/duo/id -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/dev/null -o GlobalKnownHostsFile=/etc/ssh/ssh_known_hosts")
		var b limited
		c.Stdout = &b
		c.Stderr = &b
		e := c.Run()
		out := b.String()
		if b.full {
			out += "\n… вывод сокращён\n"
		}
		return out, e
	}
	invalid := Reply{Error: "Проверьте репозиторий, ветку и подтверждение"}
	command := func(args ...string) Reply {
		v, e := run(args...)
		if e != nil {
			return Reply{Error: tail(v+" "+e.Error(), 2000)}
		}
		return Reply{OK: true, Result: v}
	}
	clean := func() bool { v, e := run("status", "--porcelain"); return v == "" && e == nil }
	branch, _ := run("symbolic-ref", "--short", "HEAD")
	branch = strings.TrimSpace(branch)
	hash, _ := run("rev-parse", "--verify", "HEAD")
	hash = strings.TrimSpace(hash)
	origin, _ := run("remote", "get-url", "origin")
	origin = strings.TrimSpace(origin)
	switch q.Op {
	case "status", "diff":
		v, _ := run("status", "--short", "--branch")
		if q.Op == "diff" {
			d, _ := run("diff", "--no-ext-diff", "--no-textconv", "HEAD", "--")
			return Reply{OK: true, Result: v + d}
		}
		if !originRE.MatchString(origin) {
			origin = "—"
		}
		branches, _ := run("branch", "--list")
		history, _ := run("log", "-6", "--oneline")
		return Reply{OK: true, Code: branch, Value: hash, Result: "origin: " + origin + "\n" + v + branches + history}
	case "key":
		if _, e := os.Stat("/home/duo/id"); os.IsNotExist(e) {
			if exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", "/home/duo/id").Run() != nil {
				return invalid
			}
		}
		b, e := os.ReadFile("/home/duo/id.pub")
		if e != nil {
			return invalid
		}
		return Reply{Result: string(b), OK: true}
	case "clone":
		if !originRE.MatchString(q.Value) || strings.Contains(q.Value, "..") || !clean() {
			return invalid
		}
		if _, e := run("rev-parse", "--verify", "HEAD"); e == nil {
			return Reply{Error: "Импорт доступен только в новом пустом проекте"}
		}
		if originRE.MatchString(origin) && origin != q.Value {
			return invalid
		}
		if origin != q.Value {
			if a := command("remote", "add", "origin", q.Value); !a.OK {
				return a
			}
		}
		if a := command("fetch", "--depth=50", "origin"); !a.OK {
			return a
		}
		if a := command("remote", "set-head", "origin", "-a"); !a.OK {
			return a
		}
		ref, e := run("symbolic-ref", "--short", "refs/remotes/origin/HEAD")
		if e != nil {
			return invalid
		}
		name := strings.TrimPrefix(strings.TrimSpace(ref), "origin/")
		if !branchRE.MatchString(name) {
			return invalid
		}
		return command("switch", "--track", "-c", name, "origin/"+name)
	case "branch", "switch":
		if !branchRE.MatchString(q.Value) {
			return invalid
		}
		if q.Op == "branch" {
			return command("switch", "-c", q.Value)
		}
		if !clean() {
			return invalid
		}
		return command("switch", q.Value)
	case "commit":
		if strings.TrimSpace(q.Value) == "" || q.Confirm != "COMMIT" {
			return invalid
		}
		if a := command("add", "-A", "--", "."); !a.OK {
			return a
		}
		return command("commit", "-m", q.Value)
	case "pull", "push":
		if !clean() || !originRE.MatchString(origin) || !branchRE.MatchString(branch) {
			return invalid
		}
		if q.Op == "pull" {
			return command("pull", "--ff-only", "origin", branch)
		}
		if branch == "main" || branch == "master" || q.Confirm != "PUSH "+branch || q.Value != hash || len(hash) != 40 {
			return invalid
		}
		return command("push", "origin", hash+":refs/heads/"+branch)
	}
	return invalid
}
