package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"syscall"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/dial"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

const (
	wallProxyAddr      = pkginfo.ProxyAddr + ":8888"
	defaultAllowedAddr = "api.github.com:443"
	defaultBlockedAddr = "example.com:443"
	defaultDirectAddr  = "1.1.1.1:443"

	proxyEnv       = "http_proxy" // marks the proxy: the env exists when the egress wall is on
	probeMax       = 5 * time.Second
	directProbeMax = time.Second
)

// probeProxy verifies the egress wall: allowed proxy traffic passes, blocked
// CONNECTs are denied, and direct TCP cannot connect. The parent verifies the
// forwarding DROP policy before this child runs, because a timeout alone proves
// no rule.
//
// No listener sweep of ProxyAddr or the dynamic docker IP: the egress wall
// doesn't guard against binds there anyway.
func probeProxy(ctx context.Context) error {
	if err := verifyShareRO(); err != nil {
		return err
	}
	if err := verifyProxyAllow(ctx, &net.Dialer{Timeout: probeMax}, wallProxyAddr, defaultAllowedAddr); err != nil {
		return err
	}
	if err := verifyProxyDeny(ctx, &net.Dialer{Timeout: probeMax}, wallProxyAddr, defaultBlockedAddr); err != nil {
		return err
	}
	return verifyNoDirectConnection(ctx, &net.Dialer{Timeout: directProbeMax}, defaultDirectAddr)
}

// The share pin's probes — vars so tests aim them at stubs.
var (
	probeShareRO = mkdirInShare
	openAllow    = openAllowFile
)

// verifyShareRO proves the share's read-only pin
func verifyShareRO() error {
	if err := roVerdict(pkginfo.ProxyMount, probeShareRO()); err != nil {
		return err
	}
	return roVerdict(pkginfo.ProxyAllowPath, openAllow())
}

// roVerdict passes only EROFS: success is the pin gone, any other errno is
// unexplained.
func roVerdict(path string, err error) error {
	switch {
	case err == nil:
		return fmt.Errorf("%s is writable — its read-only mount is gone", path)
	case !errors.Is(err, syscall.EROFS):
		return fmt.Errorf("verify share ro: %w", err)
	}
	return nil
}

func mkdirInShare() error {
	// the 0777 dir makes DAC vacuous, so only the mount can refuse.
	dir, err := os.MkdirTemp(pkginfo.ProxyMount, "ro-probe-")
	if err == nil {
		log.WarnErr("remove share probe", os.Remove(dir))
	}
	return err
}

func openAllowFile() error {
	// with root, returns EACCES whether the mount is ro or rw
	f, err := os.OpenFile(pkginfo.ProxyAllowPath, os.O_WRONLY, 0)
	if err == nil {
		log.WarnErr("close allow file", f.Close())
	}
	return err
}

func verifyProxyAllow(ctx context.Context, dialer dial.ContextDialer, proxyAddr, targetAddr string) error {
	statusCode, status, err := proxyConnectStatus(ctx, dialer, proxyAddr, targetAddr)
	if err != nil {
		return fmt.Errorf("allowed host unreachable (%s) — proxy or network is down: %w", targetAddr, err)
	}
	if httputil.IsSuccess(statusCode) {
		return nil
	}
	return fmt.Errorf("allowed host unreachable (%s) — proxy returned %s", targetAddr, status)
}

func verifyProxyDeny(ctx context.Context, dialer dial.ContextDialer, proxyAddr, targetAddr string) error {
	statusCode, status, err := proxyConnectStatus(ctx, dialer, proxyAddr, targetAddr)
	if err != nil {
		return fmt.Errorf("blocked host denial inconclusive (%s): %w", targetAddr, err)
	}
	switch {
	case status == "403 Filtered":
		return nil
	case httputil.IsSuccess(statusCode):
		return fmt.Errorf("blocked host tunnel accepted through proxy (%s) — allowlist not enforced", targetAddr)
	default:
		return fmt.Errorf("blocked host denial inconclusive (%s): proxy returned %s, want 403 Filtered", targetAddr, status)
	}
}

func proxyConnectStatus(ctx context.Context, dialer dial.ContextDialer, proxyAddr, targetAddr string) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeMax)
	defer cancel()
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Scheme: "https", Host: targetAddr}, Host: targetAddr}

	conn, closeConn, err := dial.Open(ctx, dialer, "tcp", proxyAddr)
	defer func() { log.WarnErr("close proxy CONNECT probe", closeConn()) }()
	if err != nil {
		return 0, "", fmt.Errorf("connect to proxy: %w", err)
	}

	resp, err := httputil.RoundTrip(conn, req)
	if err != nil {
		return 0, "", err
	}
	defer func() { log.WarnErr("close proxy CONNECT response", resp.Body.Close()) }()

	return resp.StatusCode, resp.Status, nil
}

func verifyNoDirectConnection(ctx context.Context, dialer dial.ContextDialer, addr string) error {
	_, closeConn, err := dial.Open(ctx, dialer, "tcp", addr)
	defer func() { log.WarnErr("close direct egress probe", closeConn()) }()
	if err == nil {
		return fmt.Errorf("direct egress connected (%s) — forwarding policy not enforced", addr)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("direct egress probe inconclusive (%s): %w", addr, ctx.Err())
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return nil // no connection observed; the separately verified DROP policy is the proof
	}
	return fmt.Errorf("direct egress probe inconclusive (%s): %w", addr, err)
}
