//go:build linux

package mountinfo

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

// mountInfoPath is replaceable so tests can supply a deterministic mount table.
var mountInfoPath = "/proc/self/mountinfo"

func isReadOnly(path string) (bool, error) {
	target, err := filepath.Abs(path)
	if err != nil {
		return false, fmt.Errorf("resolve mount path %s: %w", path, err)
	}
	target = filepath.Clean(target)

	f, err := os.Open(mountInfoPath) //nolint:gosec // fixed procfs path, replaced only by tests
	if err != nil {
		return false, fmt.Errorf("open mount info: %w", err)
	}
	defer func() { log.WarnErr("close mount info", f.Close()) }()

	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	effectiveMount := ""
	effectiveReadOnly := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 6 {
			return false, fmt.Errorf("parse mount info: malformed line %q", scanner.Text())
		}
		mount := filepath.Clean(unescape.Replace(fields[4]))
		// Is mount equal to or is ancestor of target
		if target != mount && mount != "/" && !strings.HasPrefix(target, mount+string(filepath.Separator)) {
			continue
		}
		// The longest covering mount point is the target's effective mount
		if len(mount) <= len(effectiveMount) {
			continue
		}

		readOnly := false
		for option := range strings.SplitSeq(fields[5], ",") {
			if option == "ro" {
				readOnly = true
				break
			}
		}
		effectiveMount, effectiveReadOnly = mount, readOnly
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("read mount info: %w", err)
	}
	if effectiveMount == "" {
		return false, fmt.Errorf("no mount covers %s", target)
	}
	return effectiveReadOnly, nil
}
