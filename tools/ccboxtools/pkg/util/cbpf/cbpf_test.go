package cbpf

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderDenyList_Encodes(t *testing.T) {
	tests := []struct {
		name  string
		arch  uint32
		nrs   []int
		wants []inst
	}{
		{
			"one",
			0xc00000b7,
			[]int{165},
			[]inst{
				{ldAbs, 0, 0, 4},
				{jeq, 1, 0, 0xc00000b7},
				{ret, 0, 0, retErrno | errnoPerm},
				{ldAbs, 0, 0, 0},
				{jeq, 0, 1, 165},
				{ret, 0, 0, retErrno | errnoPerm},
				{ret, 0, 0, retAllow},
			},
		},
		{
			"preserves order",
			0x80000016,
			[]int{321, 165},
			[]inst{
				{ldAbs, 0, 0, 4},
				{jeq, 1, 0, 0x80000016},
				{ret, 0, 0, retErrno | errnoPerm},
				{ldAbs, 0, 0, 0},
				{jeq, 0, 1, 321},
				{ret, 0, 0, retErrno | errnoPerm},
				{jeq, 0, 1, 165},
				{ret, 0, 0, retErrno | errnoPerm},
				{ret, 0, 0, retAllow},
			},
		},
		{
			"amd64 x32 guard",
			auditAMD64,
			nil,
			[]inst{
				{ldAbs, 0, 0, 4},
				{jeq, 1, 0, auditAMD64},
				{ret, 0, 0, retErrno | errnoPerm},
				{ldAbs, 0, 0, 0},
				{jset, 0, 1, x32SyscallBit},
				{ret, 0, 0, retErrno | errnoPerm},
				{ret, 0, 0, retAllow},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prog := renderDenyList(tt.arch, tt.nrs)

			require.Len(t, prog, 8*len(tt.wants))
			for i, want := range tt.wants {
				assert.Equal(t, want, decodeInst(t, prog, i), "instruction %d", i)
			}
		})
	}
}

func TestRenderDenyList_Evaluates(t *testing.T) {
	const (
		auditARM64 = 0xc00000b7
		listedNR   = 165
		unlistedNR = 166
	)
	tests := []struct {
		name        string
		filterArch  uint32
		requestArch uint32
		requestNR   uint32
		want        uint32
	}{
		{"foreign architecture", auditARM64, auditAMD64, unlistedNR, retErrno | errnoPerm},
		{"native listed syscall", auditARM64, auditARM64, listedNR, retErrno | errnoPerm},
		{"native unlisted syscall", auditARM64, auditARM64, unlistedNR, retAllow},
		{"amd64 listed syscall", auditAMD64, auditAMD64, listedNR, retErrno | errnoPerm},
		{"amd64 unlisted syscall", auditAMD64, auditAMD64, unlistedNR, retAllow},
		{"x32 listed syscall", auditAMD64, auditAMD64, x32SyscallBit | listedNR, retErrno | errnoPerm},
		{"x32 unlisted syscall", auditAMD64, auditAMD64, x32SyscallBit | unlistedNR, retErrno | errnoPerm},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			denyList := renderDenyList(tt.filterArch, []int{listedNR})
			assert.Equal(t, tt.want, evaluate(t, denyList, tt.requestArch, tt.requestNR))
		})
	}
}

// inst is a decoded sock_filter: code, its two jump offsets, and the constant.
type inst struct {
	code uint16
	jt   uint8
	jf   uint8
	k    uint32
}

func evaluate(t *testing.T, prog []byte, arch, nr uint32) uint32 {
	t.Helper()
	require.Zero(t, len(prog)%8)

	var run func(int, uint32) uint32
	run = func(pc int, accumulator uint32) uint32 {
		require.Less(t, pc, len(prog)/8)
		instruction := decodeInst(t, prog, pc)
		switch instruction.code {
		case ldAbs:
			switch instruction.k {
			case seccompNROffset:
				return run(pc+1, nr)
			case seccompArchOffset:
				return run(pc+1, arch)
			default:
				t.Fatalf("unsupported seccomp_data offset %d", instruction.k)
			}
		case jeq:
			return run(pc+1+jumpOffset(accumulator == instruction.k, instruction), accumulator)
		case jset:
			return run(pc+1+jumpOffset(accumulator&instruction.k != 0, instruction), accumulator)
		case ret:
			return instruction.k
		default:
			t.Fatalf("unsupported cBPF instruction %#x", instruction.code)
		}
		return 0
	}
	return run(0, 0)
}

func jumpOffset(isTrue bool, instruction inst) int {
	if isTrue {
		return int(instruction.jt)
	}
	return int(instruction.jf)
}

func decodeInst(t *testing.T, prog []byte, i int) inst {
	t.Helper()
	off := i * 8
	return inst{
		code: binary.NativeEndian.Uint16(prog[off:]),
		jt:   prog[off+2],
		jf:   prog[off+3],
		k:    binary.NativeEndian.Uint32(prog[off+4:]),
	}
}
