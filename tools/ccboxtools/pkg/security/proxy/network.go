package proxy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/security/tinyproxy"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/iptables"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/supervise"
)

// The egress wall's fixed /30 — parent: tinyproxy's listen, child: the
// workload's address. Literal: the child netns resolves no names, no shared loopback.
const (
	childIP = "169.254.100.2"

	parentVeth = "proxy-parent"
	childVeth  = "proxy-child"

	// host traffic arrives here — the default bridge's iface, where pkg/docker's publish binds land
	parentIface = "eth0"

	// The sysctls' procfs paths — consts: tests stub the readers, not the paths.
	ipForwardPath      = "/proc/sys/net/ipv4/ip_forward"
	parentRPFilterPath = "/proc/sys/net/ipv4/conf/" + parentVeth + "/rp_filter"
	childRPFilterPath  = "/proc/sys/net/ipv4/conf/" + childVeth + "/rp_filter"
	rpFilterAllPath    = "/proc/sys/net/ipv4/conf/all/rp_filter"

	// The pins — the netns sysctls are born wrong and /proc/sys is read-only,
	// so each writes through a rw proc mount, root-owned so the workload can't pre-plant it.
	pinChild = "mkdir -p /run/netns/.proc-pin && mount -t proc proc /run/netns/.proc-pin" + //nolint:dupword // fstype and source, two "proc"s
		" && echo 0 > /run/netns/.proc-pin/sys/net/ipv4/ip_forward" +
		" && echo 0 > /run/netns/.proc-pin/sys/net/ipv4/conf/all/rp_filter" +
		" && echo 1 > /run/netns/.proc-pin/sys/net/ipv4/conf/" + childVeth + "/rp_filter" + // effective is max(conf.all, conf.iface)
		" && umount /run/netns/.proc-pin && rmdir /run/netns/.proc-pin"
	pinParent = "mkdir -p /run/netns/.proc-pin && mount -t proc proc /run/netns/.proc-pin" + //nolint:dupword // fstype and source, two "proc"s
		" && echo 1 > /run/netns/.proc-pin/sys/net/ipv4/ip_forward" + // the whitelist forwards only the child-open ports into the room
		" && echo 0 > /run/netns/.proc-pin/sys/net/ipv4/conf/all/rp_filter" +
		" && echo 1 > /run/netns/.proc-pin/sys/net/ipv4/conf/" + parentVeth + "/rp_filter" + // strict only on the cable; eth0 keeps its own policy
		" && umount /run/netns/.proc-pin && rmdir /run/netns/.proc-pin"
)

// buildNetns's kernel touchpoints — package vars so tests aim them at stubs.
var (
	// runIP execs the build's `ip` rows — a var so tests aim it at a recorder.
	runIP = func(ctx context.Context, args ...string) error {
		//nolint:gosec // the build's fixed `ip` rows
		out, err := exec.CommandContext(ctx, "ip", args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("ip %s: %w\n%s", strings.Join(args, " "), err, out)
		}
		return nil
	}
	// runIPTables execs the build's `iptables` rows — a var so tests aim it at a recorder.
	runIPTables = func(ctx context.Context, args ...string) error {
		//nolint:gosec // the build's fixed iptables rows
		out, err := exec.CommandContext(ctx, "iptables", args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("iptables %s: %w\n%s", strings.Join(args, " "), err, out)
		}
		return nil
	}
	// readFilterTable reads the installed policy — a var so tests aim it at a fixture.
	readFilterTable = iptables.ReadFilter

	// runPin execs the parent-side pin script — a var so tests aim it at a recorder.
	runPin = func(ctx context.Context, script string) error {
		//nolint:gosec // the build's fixed pin scripts
		out, err := exec.CommandContext(ctx, "sh", "-c", script).CombinedOutput()
		if err != nil {
			return fmt.Errorf("sh -c %s: %w\n%s", script, err, out)
		}
		return nil
	}

	// the pins' reads: the parent's from this mount, the child's from inside
	// its netns — vars so tests aim them at stubs.
	readParentSysctl = parentSysctl
	readChildSysctl  = childSysctl

	// the tinyproxy lifecycle — a var so tests control startup's readiness boundary.
	server Server = tinyproxy.Server{}
)

// Server is the tinyproxy lifecycle used to bring the egress wall up.
type Server interface {
	WatchAllowlist(ctx context.Context, pid func() int) (<-chan error, error)
	Cmd(ctx context.Context) (*exec.Cmd, error)
	AwaitListen(ctx context.Context, cmd *exec.Cmd) error
	Reload(pid int) error
}

// CreateNetwork builds the egress wall and returns its required tinyproxy
// service; afterReady runs only after tinyproxy is ready.
func CreateNetwork(ctx context.Context, portBindings, gatewayPorts []uint16, afterReady func() error) (*supervise.Service, error) {
	if err := buildNetns(ctx, portBindings, gatewayPorts); err != nil {
		return nil, err
	}

	var readyPID atomic.Int64
	failure, err := server.WatchAllowlist(ctx, func() int { return int(readyPID.Load()) })
	if err != nil {
		return nil, err
	}
	return &supervise.Service{
		Name:       "tinyproxy",
		Failure:    failure,
		CmdToStart: server.Cmd,
		Ready: func(ctx context.Context, cmd *exec.Cmd) error {
			if err := server.AwaitListen(ctx, cmd); err != nil {
				return err
			}
			readyPID.Store(int64(cmd.Process.Pid))
			if err := server.Reload(cmd.Process.Pid); err != nil {
				return err
			}
			return afterReady()
		},
	}, nil
}

// buildNetns builds the egress wall's network: the iproute2 cable, the iptables
// whitelist, the pins — in order, so the drop policy stands before forwarding
// turns on.
func buildNetns(ctx context.Context, portBindings, gatewayPorts []uint16) error {
	for _, args := range ipArgs {
		if err := runIP(ctx, args...); err != nil {
			return fmt.Errorf("egress wall: %w", err)
		}
	}
	rows, err := ipTablesRows(portBindings, gatewayPorts)
	if err != nil {
		return err
	}
	for _, args := range rows {
		if err := runIPTables(ctx, args...); err != nil {
			return fmt.Errorf("egress wall: %w", err)
		}
	}
	if err := runPin(ctx, pinParent); err != nil {
		return fmt.Errorf("egress wall: %w", err)
	}
	if err := requirePins(ctx); err != nil {
		return err
	}
	return requireFilterPolicy(ctx)
}

// ipArgs is the egress wall's build table: one `ip` invocation per row, run
// in order — the order is load-bearing.
//
//nolint:goconst // the rows read as the shell commands they run; named tokens would obscure them
var ipArgs = [][]string{
	{"netns", "add", netnsName}, // the named netns
	{"link", "add", parentVeth, "type", "veth", "peer", "name", childVeth}, // the cable
	{"addr", "add", pkginfo.ProxyAddr + "/30", "dev", parentVeth},          // its address
	{"link", "set", parentVeth, "up"},                                      // raised

	{"link", "set", childVeth, "netns", netnsName}, // our end complete — hand the child end across

	{"-n", netnsName, "link", "set", "lo", "up"},                        // their end, from inside: the loopback
	{"-n", netnsName, "-6", "addr", "flush", "dev", "lo"},               // no IPv6: ::1 flushed
	{"-n", netnsName, "link", "set", childVeth, "addrgenmode", "none"},  // keeps it off for good — sysctl's out (read-only /proc/sys)
	{"-n", netnsName, "addr", "add", childIP + "/30", "dev", childVeth}, // its end of the cable
	{"-n", netnsName, "link", "set", childVeth, "up"},

	{"-n", netnsName, "route", "replace", "default", "via", pkginfo.ProxyAddr}, // the room's default route — once its end is up

	{"netns", "exec", netnsName, "sh", "-c", pinChild}, // the room's forwarding off, its cable end strict
}

// ipTablesBase is the egress wall's fixed iptables rows.
//
//nolint:goconst // the rows read as the shell commands they run; named tokens would obscure them
var ipTablesBase = [][]string{
	{"-P", "FORWARD", "DROP"}, // every accept below names its flow exactly
	{"-A", "INPUT", "-i", parentVeth, "-d", pkginfo.ProxyAddr, "-p", "tcp", "--dport", strconv.Itoa(pkginfo.ProxyPort), "-j", "ACCEPT"},
	{"-A", "INPUT", "-i", parentVeth, "-j", "DROP"},                                          // the child reaches no other parent listener
	{"-A", "FORWARD", "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-j", "ACCEPT"}, // the DNAT'd flows' replies leave
}

// ipTablesRows is the egress wall's iptables table — drop policy first, so a
// partial apply forwards nothing; no IPv6, the cable carries none.
//
//nolint:goconst // the rows read as the shell commands they run; named tokens would obscure them
func ipTablesRows(portBindings, gatewayPorts []uint16) ([][]string, error) {
	rows := make([][]string, 0, len(ipTablesBase)+2*(len(portBindings)+len(gatewayPorts)))
	rows = append(rows, ipTablesBase...)
	// Docker's localhost publish does not exclude bridge peers; other host containers
	// are outside ccbox's isolation boundary.
	for _, port := range portBindings {
		p := strconv.FormatUint(uint64(port), 10)
		rows = append(rows,
			[]string{"-A", "FORWARD", "-i", parentIface, "-o", parentVeth, "-d", childIP, "-p", "tcp", "--dport", p, "-j", "ACCEPT"},
			[]string{"-t", "nat", "-A", "PREROUTING", "-i", parentIface, "-p", "tcp", "--dport", p, "-j", "DNAT", "--to-destination", childIP + ":" + p},
		)
	}
	if len(gatewayPorts) > 0 {
		gwIP, err := hostGatewayIP()
		if err != nil {
			return nil, err
		}
		for _, port := range gatewayPorts {
			p := strconv.FormatUint(uint64(port), 10)
			rows = append(rows,
				[]string{"-A", "FORWARD", "-i", parentVeth, "-o", parentIface, "-d", gwIP, "-p", "tcp", "--dport", p, "-j", "ACCEPT"},
				// the room's link-local source is a martian on the host — masquerade it
				[]string{"-t", "nat", "-A", "POSTROUTING", "-o", parentIface, "-d", gwIP, "-p", "tcp", "--dport", p, "-j", "MASQUERADE"},
			)
		}
	}
	return rows, nil
}

// the gateway rows' /etc/hosts read — package vars so tests aim them at stubs.
var (
	hostsPath = "/etc/hosts"

	// hostGatewayIP answers HostGatewayHost's address; no entry refuses the
	// boot — the ask would silently reach nothing
	hostGatewayIP = func() (string, error) {
		body, err := os.ReadFile(hostsPath) // #nosec G304 -- the fixed hosts file
		if err != nil {
			return "", fmt.Errorf("egress wall: read %s: %w", hostsPath, err)
		}
		for line := range strings.SplitSeq(string(body), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[1] == pkginfo.HostGatewayHost {
				return fields[0], nil
			}
		}
		return "", fmt.Errorf("egress wall: no %s entry in %s — the host_gateway config's ports need it", pkginfo.HostGatewayHost, hostsPath)
	}
)

// pin is one sysctl one side of the cable must answer: the value the egress wall
// asserts in that side's netns.
type pin struct {
	sysctl  string
	side    string // whose netns answers the read
	kind    string // completes the error subject — the side's netns or its veth
	path    string // this mount; the child's side reads the same tree from inside its netns
	want    []string
	because string
}

const (
	parentSide         = "parent"
	childSide          = "child"
	spoofedSourceCause = "spoofed-source packets must be dropped"
)

// pins is the assert table, in order: forwarding first, then the cable ends.
var pins = []pin{
	// the parent forwards only what the whitelist accepts — the room's only door
	{
		sysctl:  "net.ipv4.ip_forward",
		side:    parentSide,
		kind:    "netns",
		path:    ipForwardPath,
		want:    []string{"1"},
		because: "the published ports and the host gateway ports forward through the parent",
	},
	// the child can reach the parent's own IPs directly — that's local
	// delivery, not forwarding; ip_forward=0 doesn't stop it, and only the
	// boot's own code could ever listen there
	{
		sysctl:  "net.ipv4.ip_forward",
		side:    childSide,
		kind:    "netns",
		path:    ipForwardPath,
		want:    []string{"0"},
		because: "the child must not forward traffic",
	},
	{
		sysctl:  "net.ipv4.conf.rp_filter",
		side:    parentSide,
		kind:    "veth",
		path:    parentRPFilterPath,
		want:    []string{"1"},
		because: spoofedSourceCause,
	},
	{
		sysctl:  "net.ipv4.conf.rp_filter",
		side:    childSide,
		kind:    "veth",
		path:    childRPFilterPath,
		want:    []string{"1"},
		because: spoofedSourceCause,
	},
	{
		sysctl:  "net.ipv4.conf.rp_filter: interface=1, all",
		side:    parentSide,
		kind:    "veth",
		path:    rpFilterAllPath,
		want:    []string{"0", "1"}, // effective is max(conf.all, conf.iface); iface is pinned to 1
		because: spoofedSourceCause,
	},
	{
		sysctl:  "net.ipv4.conf.rp_filter: interface=1, all",
		side:    childSide,
		kind:    "veth",
		path:    rpFilterAllPath,
		want:    []string{"0", "1"}, // effective is max(conf.all, conf.iface); iface is pinned to 1
		because: spoofedSourceCause,
	},
}

// requirePins asserts the pins hold — the child's only ways out are the
// parent-local tinyproxy, the port bindings, and the gateway ports.
func requirePins(ctx context.Context) error {
	for _, pin := range pins {
		body, err := pin.read(ctx)
		if err != nil {
			return fmt.Errorf("egress wall: %w", err)
		}
		if answer := strings.TrimSpace(string(body)); !slices.Contains(pin.want, answer) {
			return fmt.Errorf(
				"egress wall: %s %s: %s=%s, want %s — %s",
				pin.side, pin.kind, pin.sysctl, answer, strings.Join(pin.want, ","), pin.because,
			)
		}
	}
	return nil
}

// read answers the pin's value from its side's netns.
func (p pin) read(ctx context.Context) ([]byte, error) {
	if p.side == childSide {
		return readChildSysctl(ctx, p.path)
	}
	return readParentSysctl(ctx, p.path)
}

// parentSysctl reads a procfs path from this mount.
func parentSysctl(_ context.Context, path string) ([]byte, error) {
	body, err := os.ReadFile(path) //nolint:gosec // the fixed procfs paths
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return body, nil
}

// childSysctl reads a procfs path from inside the child netns.
func childSysctl(ctx context.Context, path string) ([]byte, error) {
	//nolint:gosec // the fixed child read
	out, err := exec.CommandContext(ctx, "ip", "netns", "exec", netnsName, "cat", path).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("ip netns exec %s cat %s: %w\n%s", netnsName, path, err, out)
	}
	return out, nil
}

func requireFilterPolicy(ctx context.Context) error {
	table, err := readFilterTable(ctx)
	if err != nil {
		return fmt.Errorf("egress wall: verify filter policy: %w", err)
	}
	if table.Chains["FORWARD"].Policy != "DROP" {
		return errors.New("egress wall: filter policy mismatch: want -P FORWARD DROP")
	}
	input := table.Chains["INPUT"]
	allowAt := input.RuleIndex(ipTablesBase[1])
	if allowAt < 0 || input.RuleIndex(ipTablesBase[2]) != allowAt+1 {
		return errors.New("egress wall: filter policy mismatch: want ordered tinyproxy allow and proxy-parent INPUT drop")
	}
	return nil
}
