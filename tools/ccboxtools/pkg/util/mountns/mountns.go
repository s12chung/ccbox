// Package mountns protects the filesystems exposed inside a private mount namespace.
package mountns

import (
	"errors"
	"fmt"
	"math/bits"
	"os"

	"golang.org/x/sys/unix"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/kernel"
)

const (
	msReadOnly uintptr = 1
	msNoSuid   uintptr = 2
	msNoDev    uintptr = 4
	msNoExec   uintptr = 8
	msRemount  uintptr = 32
	msBind     uintptr = 4096
	msRec      uintptr = 16384

	procMountFlags      = msNoSuid | msNoDev | msNoExec
	protectedMountFlags = msReadOnly | procMountFlags
)

var (
	maskedProcDirs = []string{
		"/proc/acpi",
		"/proc/asound",
		"/proc/scsi",
	}
	maskedProcFiles = []string{
		"/proc/interrupts",
		"/proc/kcore",
		"/proc/keys",
		"/proc/latency_stats",
		"/proc/sched_debug",
		"/proc/timer_list",
		"/proc/timer_stats",
	}
	readOnlyProcPaths = []string{
		"/proc/bus",
		"/proc/fs",
		"/proc/irq",
		"/proc/sys",
		"/proc/sysrq-trigger",
	}
)

// Protect restores the filesystem protections hidden by a fresh mount namespace.
func Protect() error {
	if err := mountPrivateIPC(); err != nil {
		return err
	}
	if err := kernel.MountFS("", "/proc", "", msRemount|procMountFlags, "hidepid=2"); err != nil {
		return fmt.Errorf("protect procfs: %w", err)
	}
	for _, path := range maskedProcDirs {
		if err := maskDir(path); err != nil {
			return err
		}
	}
	for _, path := range maskedProcFiles {
		if err := maskFile(path); err != nil {
			return err
		}
	}
	for _, path := range readOnlyProcPaths {
		if err := mountReadOnly(path); err != nil {
			return err
		}
	}
	// Read-only /sys can expose parent-interface metadata; that metadata-only
	// boundary is accepted instead of rebuilding Docker's sysfs masks here.
	return nil
}

func mountPrivateIPC() error {
	var stats unix.Statfs_t
	if err := unix.Statfs("/dev/shm", &stats); err != nil {
		return fmt.Errorf("inspect /dev/shm size: %w", err)
	}
	if stats.Bsize <= 0 {
		return fmt.Errorf("inspect /dev/shm size: invalid block size %d", stats.Bsize)
	}
	high, shmSize := bits.Mul64(stats.Blocks, uint64(stats.Bsize)) //nolint:gosec // positivity is checked before converting the kernel value
	if high != 0 {
		return errors.New("inspect /dev/shm size: capacity overflows uint64")
	}
	if err := kernel.MountFS("tmpfs", "/dev/shm", "tmpfs", procMountFlags, fmt.Sprintf("mode=1777,size=%d", shmSize)); err != nil {
		return fmt.Errorf("mount private /dev/shm: %w", err)
	}
	if err := kernel.MountFS("mqueue", "/dev/mqueue", "mqueue", procMountFlags, ""); err != nil {
		return fmt.Errorf("mount private /dev/mqueue: %w", err)
	}
	return nil
}

func maskDir(path string) error  { return mountExisting("tmpfs", path, "tmpfs", protectedMountFlags) }
func maskFile(path string) error { return mountExisting("/dev/null", path, "", msBind) }

func mountReadOnly(path string) error {
	if err := mountExisting(path, path, "", msBind|msRec); err != nil {
		return err
	}
	return mountExisting("", path, "", msBind|msRec|msRemount|protectedMountFlags)
}

func mountExisting(source, target, fsType string, flags uintptr) error {
	if _, err := os.Stat(target); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("inspect path %s: %w", target, err)
	}
	if err := kernel.MountFS(source, target, fsType, flags, ""); err != nil {
		return fmt.Errorf("mount path %s: %w", target, err)
	}
	return nil
}
