package docker

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

func TestHoldersDir(t *testing.T) {
	testutil.Home(t)
	assert.True(t, filepath.IsAbs(HoldersDir("ccbox-proj")), "the holders dir sits under the user dir")
	assert.True(t, strings.HasSuffix(HoldersDir("ccbox-proj"), filepath.Join("devbox-holders", "ccbox-proj")),
		"one holders dir per devbox, keyed by its name")
}

func TestDevboxStatus(t *testing.T) {
	const name = "ccbox-proj"
	tests := []struct {
		name, state    string
		isForegrounded bool
		holders        int
		wantExecs      int
		message        string
	}{
		{"StoppedHoldsNoSession", "exited", false, 0, 0, ""},
		{"RunningWithoutSessions", "running", false, 0, 0, ""},
		{"ForegroundAloneCountsAsZeroExecs", "running", true, 1, 0, ""},
		{"ForegroundCountsBeyondItsExecs", "running", true, 3, 2, ""},
		{
			"HolderWithoutForegroundCountsAsOneExec", "running", false, 1, 1,
			"the run joins before it takes its mark: the boot window counts it as an exec, never below zero",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testutil.Home(t)
			o := RunOptions{Name: name, HoldersDir: HoldersDir(name)}
			noop := func() error { return nil }
			for range tt.holders {
				leave, err := flock.MultiFlock{Dir: o.HoldersDir}.Join(noop, noop, nil)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, klean.SwallowErr(leave, flock.ErrNotLast)()) })
			}
			if tt.isForegrounded {
				release, err := takeForegroundMark(o)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, release()) })
			}

			status, err := devboxStatus(container.Summary{Names: []string{"/" + name}, State: tt.state})
			require.NoError(t, err)
			assert.Equal(t, DevboxStatus{Name: name, State: tt.state, Execs: tt.wantExecs, Foreground: tt.isForegrounded}, status, tt.message)
		})
	}
}

func TestIsForegrounded(t *testing.T) {
	markPath := filepath.Join(t.TempDir(), "foreground")

	foreground, err := isForegrounded(markPath)
	require.NoError(t, err)
	assert.False(t, foreground, "a free mark foregrounds no one")

	mark, err := flock.TryEx(markPath)
	require.NoError(t, err)
	defer func() { require.NoError(t, mark.Release()) }()

	foreground, err = isForegrounded(markPath)
	require.NoError(t, err)
	assert.True(t, foreground)
}
