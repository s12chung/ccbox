package clipboard

import (
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolForOS(t *testing.T) {
	for _, tc := range []struct {
		name, wayland, display string
		want                   tool
	}{
		{"Wayland", "wayland-0", "", wlPaste{}},
		{"XWayland", "wayland-0", ":1", wlPaste{}},
		{"X11", "", ":1", xclip{}},
		{"Headless", "", "", unavailableTool{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)
			t.Setenv("DISPLAY", tc.display)

			assert.IsType(t, tc.want, toolForOS())
		})
	}
}

func TestIsEmptySelection(t *testing.T) {
	t.Setenv("LC_ALL", "POSIX")
	_, err := run(t.Context(), "sh", "-c", `printf ' %s\r\n' "$LC_ALL" >&2; exit 1`)
	require.Error(t, err)
	assert.True(t, isEmptySelection(err, "C"))
	assert.False(t, isEmptySelection(err, "other"))

	_, err = run(t.Context(), "sh", "-c", `printf C >&2; exit 2`)
	require.Error(t, err)
	assert.False(t, isEmptySelection(err, "C"))
}

func TestTool_ListFormats_MissingExecutable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		name string
		tool tool
		want string
	}{
		{"Wayland", wlPaste{}, "install wl-clipboard"},
		{"X11", xclip{}, "install xclip"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.tool.listFormats(t.Context())
			require.ErrorIs(t, err, exec.ErrNotFound)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}
