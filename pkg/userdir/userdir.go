// Package userdir resolves ccbox's per-user directory for configs and persistent storage.
package userdir

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Dir is ccbox's per-user directory: ~/.ccbox.
func Dir() string { return filepath.Join(MustHome(), ".ccbox") }

// ConfigDir is ccbox's per-user config directory: ~/.ccbox/config
func ConfigDir() string { return path.Join(Dir(), "config") }

// HarnessConfig is the parent directory for native harness configs: ~/.ccbox/harness-config
func HarnessConfig() string { return filepath.Join(Dir(), "harness-config") }

// Logs is ccbox's per-user log directory: ~/.ccbox/logs
func Logs() string { return filepath.Join(Dir(), "logs") }

// Tmp is ccbox's per-user scratch directory: ~/.ccbox/tmp
func Tmp() string { return path.Join(Dir(), "tmp") }

// Runs is ccbox's per-user run registry directory: ~/.ccbox/tmp/runs
func Runs() string { return path.Join(Tmp(), "runs") }

// MustHome is the user's home dir; it panics on an unresolvable one.
func MustHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(fmt.Sprintf("userdir: %v", err))
	}
	return home
}

// Tilde abbreviates the home dir in p as ~/... for display. Paths outside home (and
// a home that can't be resolved) come back unchanged.
func Tilde(p string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	sep := string(filepath.Separator)
	switch {
	case p == home:
		return "~"
	case strings.HasPrefix(p, home+sep):
		return "~" + sep + strings.TrimPrefix(p, home+sep)
	}
	return p
}
