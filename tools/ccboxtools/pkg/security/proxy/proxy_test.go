package proxy

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSameNetNS(t *testing.T) {
	// the verdict is keyed to the environment — an egress-walled devbox sits in the
	// pinned netns, anything else doesn't — so compare against the files directly
	// (a missing procfs just means not in the netns, like SameNetNS reads it)
	self, selfErr := os.Stat("/proc/self/ns/net")
	pinned, pinnedErr := os.Stat(netnsPath)
	inNetns := selfErr == nil && pinnedErr == nil && os.SameFile(self, pinned)
	assert.Equal(t, inNetns, SameNetNS())
}

func TestRequireNetNS(t *testing.T) {
	// in an egress-walled devbox the test process itself sits in the pinned
	// netns: both verdicts are correct, keyed to the live environment
	if SameNetNS() {
		require.NoError(t, RequireNetNS())
		return
	}
	err := RequireNetNS()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not in the egress wall's netns")
}
