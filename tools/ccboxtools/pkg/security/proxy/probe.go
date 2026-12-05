package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/dial"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/httputil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/mountinfo"
)

const (
	wallProxyAddr      = pkginfo.ProxyAddr + ":8888"
	defaultAllowedAddr = "api.github.com:443"
	defaultBlockedAddr = "example.com:443"
	defaultDirectAddr  = "1.1.1.1:443"

	probeMax       = 5 * time.Second
	directProbeMax = time.Second
)

// Validate proves the egress wall: allowed proxy traffic passes, blocked
// CONNECTs are denied, and direct TCP cannot connect. The parent verifies the
// forwarding DROP policy before this child runs, because a timeout alone proves
// no rule.
//
// No listener sweep: requireFilterPolicy verifies that the child veth can
// reach only tinyproxy on the parent.
func Validate(ctx context.Context) error {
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

// The allow-file mount probe — a var so tests aim it at a stub.
var probeAllowReadOnly = mountinfo.IsReadOnly

// verifyShareRO proves the allow file's read-only bind from mount metadata.
func verifyShareRO() error {
	readOnly, err := probeAllowReadOnly(pkginfo.ProxyAllowPath)
	if err != nil {
		return fmt.Errorf("verify allow file mount: %w", err)
	}
	if !readOnly {
		return fmt.Errorf("%s is writable — its read-only mount is gone", pkginfo.ProxyAllowPath)
	}
	return nil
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
