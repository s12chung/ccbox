//go:build docker

package dock

import (
	"bytes"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunToExit_Docker_NonzeroExit(t *testing.T) {
	ctxD := testCtxD(t)
	id := testContainer(t, ctxD, &container.Config{
		Image: testBusyBox(t, ctxD),
		Cmd:   []string{"sh", "-c", "echo stdout; echo stderr >&2; exit 17"},
	}, &container.HostConfig{NetworkMode: "none"})

	var logs bytes.Buffer
	err := RunToExit(ctxD, id, &logs)
	t.Logf("container %s: %.512s", id, logs.String())
	require.EqualError(t, err, "container exited 17")
	assert.ElementsMatch(t, []string{"stdout", "stderr"}, strings.Fields(logs.String()))
}
