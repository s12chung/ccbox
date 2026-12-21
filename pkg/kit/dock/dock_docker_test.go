//go:build docker

package dock

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInspectRunning_Docker_Missing(t *testing.T) {
	_, err := InspectRunning(testCtxD(t), "ccbox-missing-"+rand.Text())
	require.ErrorIs(t, err, ErrNotRunning)
}
