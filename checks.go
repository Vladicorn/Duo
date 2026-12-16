package main

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

// Run only for explicitly selected, trusted Go projects.
func goCheck(ctx context.Context, dir string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-p", "1", "./...")
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var log limited
	cmd.Stdout = &log
	cmd.Stderr = &log
	err := cmd.Run()
	status := "OK"
	if err != nil {
		status = err.Error()
	}
	return fmt.Sprintf("go test -p 1 ./... — %s\n%s", status, tail(log.String(), 5000)), err == nil
}
