// Package cbpf renders seccomp's classic-BPF programs — the raw native-endian
// sock_filter arrays setpriv's --seccomp-filter reads.
package cbpf

import (
	"encoding/binary"
	"errors"
	"runtime"
)

// auditArches maps the build arch onto the seccomp reader's AUDIT_ARCH wire
// value.
var auditArches = map[string]uint32{
	"amd64":   auditAMD64,
	"arm64":   0xc00000b7,
	"ppc64le": 0xc0000015,
	"riscv64": 0xc00000f3,
	"s390x":   0x80000016,
}

// RenderDenyList renders an arch-checked deny list over the names' wire
// numbers — a second, stricter filter the kernel stacks beside the
// container's. A name without a wire number is an error, never a silent zero.
func RenderDenyList(names []string) ([]byte, error) {
	nrs, err := syscallNrs(names)
	if err != nil {
		return nil, err
	}
	arch, ok := auditArches[runtime.GOARCH]
	if !ok {
		return nil, errors.New("no AUDIT_ARCH for this build arch")
	}
	return renderDenyList(arch, nrs), nil
}

const (
	auditAMD64    = 0xc000003e
	x32SyscallBit = 0x40000000
)

// renderDenyList encodes the program.
func renderDenyList(auditArch uint32, nrs []int) []byte {
	prog := make(program, 0, 8*(2*len(nrs)+7))
	prog.loadAuditArch()
	prog.denyUnlessEqual(auditArch)
	prog.loadSyscallNumber()
	if auditArch == auditAMD64 {
		prog.denyIfSet(x32SyscallBit)
	}
	for _, nr := range nrs {
		prog.denyIfEqual(uint32(nr)) //nolint:gosec // syscall numbers fit a word
	}
	prog.allow()
	return prog
}

// The program's wire numbers are frozen kernel ABI.
const (
	ldAbs = 0x20 // BPF_LD | BPF_W | BPF_ABS — a word at a seccomp_data offset
	jeq   = 0x15 // BPF_JMP | BPF_JEQ | BPF_K
	jset  = 0x45 // BPF_JMP | BPF_JSET | BPF_K
	ret   = 0x06 // BPF_RET | BPF_K

	retErrno  = 0x00050000 // SECCOMP_RET_ERRNO — the errno carried in the low bits
	retAllow  = 0x7fff0000 // SECCOMP_RET_ALLOW
	errnoPerm = 1
	retEPERM  = retErrno | errnoPerm

	seccompNROffset   = 0
	seccompArchOffset = 4
)

type program []byte

func (p *program) loadAuditArch()               { p.append(ldAbs, 0, 0, seccompArchOffset) }
func (p *program) loadSyscallNumber()           { p.append(ldAbs, 0, 0, seccompNROffset) }
func (p *program) denyUnlessEqual(value uint32) { p.append(jeq, 1, 0, value); p.deny() }
func (p *program) denyIfEqual(value uint32)     { p.append(jeq, 0, 1, value); p.deny() }
func (p *program) denyIfSet(mask uint32)        { p.append(jset, 0, 1, mask); p.deny() }
func (p *program) deny()                        { p.append(ret, 0, 0, retEPERM) }
func (p *program) allow()                       { p.append(ret, 0, 0, retAllow) }

func (p *program) append(code uint16, jt, jf uint8, k uint32) {
	*p = binary.NativeEndian.AppendUint16(*p, code)
	*p = append(*p, jt, jf)
	*p = binary.NativeEndian.AppendUint32(*p, k)
}
