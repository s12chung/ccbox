package proxy

import (
	"context"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateChild_ProbeFails(t *testing.T) {
	// the share pin is the other probe's subject: aim it at a stub so this test
	// stays on the policy
	probeShareRO = func() error { return syscall.EROFS }
	openAllow = func() error { return syscall.EROFS }
	t.Cleanup(func() { probeShareRO = mkdirInShare })
	t.Cleanup(func() { openAllow = openAllowFile })

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := ValidateChild(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "allowed host unreachable")
}
