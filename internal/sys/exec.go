// Package sys talks to the host: systemd, journald, /proc, nginx and files.
package sys

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Run executes a command with a timeout and returns trimmed stdout.
// On failure the error includes stderr.
func Run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(cmd.Environ(), "LANG=C.UTF-8", "SYSTEMD_COLORS=0", "SYSTEMD_PAGER=")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if ctx.Err() == context.DeadlineExceeded {
			msg = "timed out"
		}
		return out.String(), fmt.Errorf("%s: %v: %s", name, err, msg)
	}
	return out.String(), nil
}

// Combined runs a command and returns stdout+stderr together (used for
// validators like `nginx -t` whose useful output is on stderr).
func Combined(timeout time.Duration, name string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(cmd.Environ(), "LANG=C.UTF-8", "SYSTEMD_COLORS=0")
	b, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(b)), err == nil
}

func Has(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}
