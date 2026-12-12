//go:build !linux

package dock

import (
	"context"
	"net"
)

func listenBridge(context.Context, string) (net.Listener, error) {
	return nil, nil //nolint:nilnil // Docker Desktop shares the loopback listener, so no bridge listener is needed.
}
