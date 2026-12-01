// Package dial handles bounded connections and listener readiness.
package dial

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
)

const (
	poll      = 100 * time.Millisecond
	tcpListen = "0A"
)

// ContextDialer is Open's connection contract.
type ContextDialer interface {
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

// Open returns a connection bounded by ctx and its teardown.
func Open(ctx context.Context, dialer ContextDialer, network, addr string) (net.Conn, func() error, error) {
	var clean klean.Joiner

	conn, err := dialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, clean.Run, err
	}
	clean.Push("close connection", klean.SwallowErr(conn.Close, net.ErrClosed))

	closeResult := make(chan error, 1)
	stopClose := context.AfterFunc(ctx, func() { closeResult <- conn.Close() })
	clean.Push("stop context close", func() error {
		if stopClose() {
			return nil
		}
		return <-closeResult
	})

	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, clean.Run, fmt.Errorf("set deadline: %w", err)
		}
	}
	return conn, clean.Run, nil
}

// AwaitListen waits until procfs shows a socket LISTENing on port in the pid's
// netns (0 = this process), bounded by timeout — no dial, so the probe never logs.
func AwaitListen(ctx context.Context, pid int, port int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		if listening(pid, port) {
			return nil
		}
		if ctx.Err() != nil {
			return fmt.Errorf("port %d never listened: %w", port, ctx.Err())
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("port %d never listened", port)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("port %d never listened: %w", port, ctx.Err())
		case <-time.After(poll):
		}
	}
}

// listening reports whether procfs shows a socket LISTENing on port in the
// pid's netns — its /proc/<pid>/net tcp tables; 0 names this process's own.
func listening(pid, port int) bool {
	if pid == 0 {
		pid = os.Getpid()
	}
	for _, name := range []string{"tcp", "tcp6"} {
		body, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/net/" + name) //nolint:gosec // the fixed procfs path
		if err != nil {
			continue // a missing table holds no listener
		}
		for line := range strings.SplitSeq(string(body), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 4 || fields[3] != tcpListen {
				continue
			}
			_, portHex, found := strings.Cut(fields[1], ":")
			if !found {
				continue // the table's header row
			}
			if parsed, err := strconv.ParseUint(portHex, 16, 16); err == nil && int(parsed) == port {
				return true
			}
		}
	}
	return false
}
