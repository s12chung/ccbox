// Package proxy builds and validates the optional egress wall.
package proxy

import (
	"fmt"
	"os"
)

// The egress wall's pinned child netns: the fixed name every entry aims at —
// the build's pin, the sessions' nsenter, the drop's proof.
const (
	proxyEnv = "http_proxy" // present only when the egress wall is enabled

	netnsName  = "egress-wall"
	netnsPath  = "/run/netns/" + netnsName
	nsenterBin = "nsenter"
)

// NetworkChain returns the command prefix that enters the egress wall.
func NetworkChain() []string { return []string{nsenterBin, "--net=" + netnsPath, "--"} }

// Proxied reports the proxy env's presence — the env vars exist only when the
// egress wall does (`ccbox --no-proxy` runs without them).
func Proxied() bool { return os.Getenv(proxyEnv) != "" }

// SameNetNS reports whether this process already sits in the pinned child netns.
func SameNetNS() bool {
	self, err := os.Stat("/proc/self/ns/net")
	if err != nil {
		return false
	}
	pinned, err := os.Stat(netnsPath)
	return err == nil && os.SameFile(self, pinned)
}

// RequireNetNS proves residence in the pinned child netns — the egress wall's half of
// a drop's proof.
func RequireNetNS() error {
	if !SameNetNS() {
		return fmt.Errorf("not in the egress wall's netns (%s)", netnsPath)
	}
	return nil
}
