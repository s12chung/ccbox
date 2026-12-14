// Package cmdgen runs fixed binaries with caller-supplied arguments.
package cmdgen

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

// SelfArgv returns this executable followed by args.
func SelfArgv(args ...string) ([]string, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return append([]string{self}, args...), nil
}

// StartDetached starts bin in its own session. The caller must Wait on the returned command.
func StartDetached(ctx context.Context, logPath, bin string, args ...string) (*exec.Cmd, error) {
	const dirMode, fileMode = 0o755, 0o644
	if err := os.MkdirAll(filepath.Dir(logPath), dirMode); err != nil {
		return nil, err
	}
	stderr, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode) // #nosec G304 -- caller's log file
	if err != nil {
		return nil, err
	}
	defer log.Defer("close child log", stderr.Close)

	cmd := exec.CommandContext(context.WithoutCancel(ctx), bin, args...) // #nosec G204 -- callers supply fixed commands.
	// A new Setsid keeps terminal hangups and Ctrl+C from reaching the child.
	cmd.Stderr, cmd.SysProcAttr = stderr, &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// Stdio returns bin's long-lived command, wired to this process's stdio — the
// child speaks through the container's tty and logs.
func Stdio(ctx context.Context, bin string, args ...string) *exec.Cmd {
	// #nosec G204 -- the caller's own fixed binary and args
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd
}

// SyscallCmd is bin's one-shot exec: the process is replaced in place, its
// pid and TTY preserved — the shell's `exec` semantics.
type SyscallCmd struct {
	Bin  string
	Args []string
}

// Run looks bin up and execs it, erroring when it's absent.
func (s SyscallCmd) Run() error {
	path, err := exec.LookPath(s.Bin)
	if err != nil {
		return err
	}
	// #nosec G204 -- the entrypoint's own binaries, argv fixed at the call sites
	return syscall.Exec(path, append([]string{s.Bin}, s.Args...), os.Environ())
}

// LimitedOutput returns an unstarted command with each stream capped at limit bytes.
func LimitedOutput(ctx context.Context, limit int, bin string, args ...string) *LimitedCmd {
	cmd := &LimitedCmd{
		Cmd:    exec.CommandContext(ctx, bin, args...), // #nosec G204 -- callers supply fixed commands.
		stdout: buffer{limit: limit, data: []byte{}},
		stderr: buffer{limit: limit, data: []byte{}},
	}
	cmd.Stdout, cmd.Stderr = &cmd.stdout, &cmd.stderr
	return cmd
}

// LimitedCmd captures bounded stdout and stderr separately.
type LimitedCmd struct {
	*exec.Cmd

	stdout, stderr buffer
}

// Run attaches captured diagnostics to exec.ExitError without printing them.
func (cmd *LimitedCmd) Run() error {
	err := cmd.Cmd.Run()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		exitErr.Stderr = cmd.stderr.data
	}
	return err
}

// Output runs the command and returns its bounded stdout.
func (cmd *LimitedCmd) Output() ([]byte, error) {
	err := cmd.Run()
	return cmd.stdout.data, err
}

type buffer struct {
	limit int
	data  []byte
}

func (out *buffer) Write(p []byte) (int, error) {
	if len(p) > out.limit-len(out.data) {
		return 0, fmt.Errorf("command output exceeds %d bytes", out.limit)
	}
	out.data = append(out.data, p...)
	return len(p), nil
}
