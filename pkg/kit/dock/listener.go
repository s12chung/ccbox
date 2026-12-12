package dock

import (
	"context"
	"errors"
	"net"
	"runtime"
)

// ListenHost binds host and container listeners, sharing loopback on Docker Desktop.
//
// The caller owns the returned listeners and must close them.
func ListenHost(ctx context.Context, port string) ([]net.Listener, error) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return nil, errors.New("host listeners require Linux or macOS")
	}
	var lc net.ListenConfig
	local, err := lc.Listen(ctx, "tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, err
	}

	bridge, err := listenBridge(ctx, port)
	if err != nil {
		return nil, errors.Join(err, local.Close())
	}
	if bridge == nil {
		return []net.Listener{local}, nil
	}

	return []net.Listener{local, bridge}, nil
}
