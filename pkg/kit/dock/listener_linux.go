package dock

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"syscall"

	"github.com/docker/docker/api/types/network"
	"github.com/s12chung/firm"
	"github.com/s12chung/firm/rule"
	"golang.org/x/sys/unix"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

func listenBridge(ctx context.Context, port string) (net.Listener, error) {
	ctxD, err := NewCtxD(ctx)
	if err != nil {
		return nil, err
	}
	defer log.Defer("close Docker client", ctxD.D.Close)

	bridge, err := ctxD.D.NetworkInspect(ctx, "bridge", network.InspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect Docker bridge: %w", err)
	}
	gateway, err := newGateway(bridge, port)
	if err != nil {
		return nil, err
	}
	return gateway.listen(ctx)
}

type gateway struct {
	Driver  string
	Device  string
	Address string
}

var gatewayValidator = firm.Fields[gateway](firm.RuleMap{
	"Driver": {rule.Equal[string]{To: "bridge"}},
	// Without a device name, Linux accepts traffic from other interfaces too
	"Device":  {rule.Len{Min: 1, Max: unix.IFNAMSIZ - 1}, rule.Match{Regexp: regexp.MustCompile(`^[^\x00]+$`)}},
	"Address": {rule.Present{}},
})

func newGateway(bridge network.Inspect, port string) (gateway, error) {
	g := gateway{Driver: bridge.Driver, Device: bridge.Options["com.docker.network.bridge.name"]}
	// loop through the bridge's network interface's ips
	for _, config := range bridge.IPAM.Config {
		ip, err := netip.ParseAddr(config.Gateway)
		if err == nil && ip.Is4() && ip.IsGlobalUnicast() {
			g.Address = net.JoinHostPort(ip.String(), port)
			break
		}
	}
	if err := gatewayValidator.ValidateAny(g).ToNil(); err != nil {
		return gateway{}, fmt.Errorf("invalid Docker bridge IPv4 gateway: %w", err)
	}
	return g, nil
}

func (g gateway) listen(ctx context.Context) (net.Listener, error) {
	lc := net.ListenConfig{
		Control: func(_, _ string, c syscall.RawConn) error {
			var bindErr error
			// accept only traffic from g.Device
			if err := c.Control(func(fd uintptr) { bindErr = unix.BindToDevice(int(fd), g.Device) }); err != nil {
				return err
			}
			return bindErr
		},
	}
	return lc.Listen(ctx, "tcp4", g.Address)
}
