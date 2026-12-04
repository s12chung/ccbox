package proxy

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

func TestVerifyShareRO(t *testing.T) {
	tests := []struct {
		name     string
		shareErr error
		allowErr error
		wantErr  string
	}{
		{"pinned", syscall.EROFS, syscall.EROFS, ""},
		{"share writable", nil, syscall.EROFS, pkginfo.ProxyMount + " is writable"},
		{"allow writable", syscall.EROFS, nil, pkginfo.ProxyAllowPath + " is writable"},
		{"denied another way", syscall.EACCES, syscall.EROFS, "verify share ro"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			probeShareRO = func() error { return tt.shareErr }
			openAllow = func() error { return tt.allowErr }
			t.Cleanup(func() { probeShareRO = mkdirInShare })
			t.Cleanup(func() { openAllow = openAllowFile })

			err := verifyShareRO()

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestValidate_ProxyUnavailable(t *testing.T) {
	probeShareRO = func() error { return syscall.EROFS }
	openAllow = func() error { return syscall.EROFS }
	t.Cleanup(func() { probeShareRO = mkdirInShare })
	t.Cleanup(func() { openAllow = openAllowFile })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := Validate(ctx)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "allowed host unreachable")
}

func TestWallProxyAddr_PinsTheWallProxy(t *testing.T) {
	assert.Equal(t, wallProxyAddr, fmt.Sprintf("%s:%d", pkginfo.ProxyAddr, pkginfo.ProxyPort))
}

func TestVerifyProxyAllow(t *testing.T) {
	tests := []struct {
		name     string
		response string
		wantErr  string
	}{
		{"accepted", "HTTP/1.1 200 Connection established\r\n\r\n", ""},
		{"filtered", "HTTP/1.1 403 Filtered\r\nContent-Length: 0\r\n\r\n", "allowed host unreachable"},
		{"upstream failure", "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n", "allowed host unreachable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verifyProxyAllow(t.Context(), &net.Dialer{Timeout: probeMax}, responseListener(t, tt.response), defaultAllowedAddr)

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestVerifyProxyDeny(t *testing.T) {
	tests := []struct {
		name     string
		response string
		wantErr  string
	}{
		{"denied", "HTTP/1.1 403 Filtered\r\nContent-Length: 0\r\n\r\n", ""},
		{"tunnel accepted", "HTTP/1.1 200 Connection established\r\n\r\n", "tunnel accepted"},
		{"upstream failure", "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n", "denial inconclusive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := verifyProxyDeny(t.Context(), &net.Dialer{Timeout: probeMax}, responseListener(t, tt.response), defaultBlockedAddr)

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestVerifyProxyDeny_ContextCanceled(t *testing.T) {
	dialer := probeDialFunc(func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := verifyProxyDeny(ctx, dialer, wallProxyAddr, defaultBlockedAddr)

	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "denial inconclusive")
}

func TestVerifyNoDirectConnection_ConnectedWithoutHTTP(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, listener.Close()) })
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			defer func() { assert.NoError(t, conn.Close()) }()
			<-time.After(time.Second)
		}
	}()

	err = verifyNoDirectConnection(t.Context(), &net.Dialer{Timeout: directProbeMax}, listener.Addr().String())
	require.ErrorContains(t, err, "direct egress connected")
}

func TestVerifyNoDirectConnection_Timeout(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"deadline exceeded", os.ErrDeadlineExceeded},
		{"network timeout", &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(1, 1, 1, 1), Port: 443}, Err: syscall.ETIMEDOUT}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dialer := probeDialFunc(func(context.Context, string, string) (net.Conn, error) {
				return nil, tt.err
			})
			require.NoError(t, verifyNoDirectConnection(t.Context(), dialer, defaultDirectAddr))
		})
	}
}

func TestVerifyNoDirectConnection_ContextCanceled(t *testing.T) {
	dialer := probeDialFunc(func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := verifyNoDirectConnection(ctx, dialer, defaultDirectAddr)

	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "probe inconclusive")
}

type probeDialFunc func(context.Context, string, string) (net.Conn, error)

func (f probeDialFunc) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f(ctx, network, addr)
}

func responseListener(t *testing.T, response string) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, listener.Close()) })
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { assert.NoError(t, conn.Close()) }()
		_, _ = http.ReadRequest(bufio.NewReader(conn))
		_, _ = conn.Write([]byte(response))
	}()
	return listener.Addr().String()
}
