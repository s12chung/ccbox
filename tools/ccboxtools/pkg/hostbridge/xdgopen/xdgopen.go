// Package xdgopen replaces xdg-open's non-file URI handling with the host bridge.
package xdgopen

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/cmdgen"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/installutil"
)

// InstallShim puts the shim ahead of VNC's /usr/bin/xdg-open on PATH.
func InstallShim() error {
	return installutil.ReplaceSymlink("/opt/ccbox/shims/xdg-open", "/usr/local/bin/xdg-open")
}

// Parse leaves argument errors and file handling to native xdg-open.
func Parse(args []string) (hostbridge.Command, error) {
	if isHostTarget(args) {
		return openURICmd(args[0]), nil
	}
	return nativeCmd{Bin: "/usr/bin/xdg-open", Args: args}, nil
}

func isHostTarget(args []string) bool {
	// Delegate argument errors: https://github.com/sailfishos-mirror/xdg-utils/blob/v1.2.1/scripts/xdg-open.in#L568-L591
	if len(args) != 1 {
		return false
	}
	// Match is_file_url_or_path: https://github.com/sailfishos-mirror/xdg-utils/blob/v1.2.1/scripts/xdg-open.in#L80-L87
	if strings.HasPrefix(args[0], "file://") {
		return false
	}
	// Match has_url_scheme: https://github.com/sailfishos-mirror/xdg-utils/blob/v1.2.1/scripts/xdg-open.in#L74-L77
	return regexp.MustCompile(`^[[:alpha:]][[:alpha:][:digit:]+.\-]*:`).MatchString(args[0])
}

var client = hostbridge.NewClient("uri-handling")

type openURICmd string

func (c openURICmd) Run(ctx context.Context) ([]byte, error) {
	return client.Request(ctx, http.MethodPost, "", strings.NewReader(string(c)), nil)
}

type nativeCmd cmdgen.SyscallCmd

func (c nativeCmd) Run(context.Context) ([]byte, error) { return nil, cmdgen.SyscallCmd(c).Run() }
