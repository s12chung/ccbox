package imageclipboard

import (
	"errors"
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

			selected, ok := toolForOS().(linuxTool)
			require.True(t, ok)
			assert.IsType(t, tc.want, selected.tool)
		})
	}
}

func TestLinuxTool_ReadPNG_SkipsUnavailableImage(t *testing.T) {
	for _, tc := range []struct {
		name, formats string
		probeErr      error
	}{
		{"TextOnly", "text/plain", nil},
		{"FailedProbeWithPartialOutput", pngFormat, errors.New("probe failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{formats: tc.formats, probeErr: tc.probeErr}

			data, err := linuxTool{tool}.readPNG(t.Context())
			require.ErrorIs(t, err, tc.probeErr)
			assert.Nil(t, data)
			assert.Equal(t, 1, tool.probes)
			assert.Zero(t, tool.reads)
		})
	}
}

func TestLinuxTool_ReadPNG_ReadsAvailableImage(t *testing.T) {
	png := fixedPNG(t)
	tool := &fakeTool{formats: "text/plain\nimage/png\n", data: png}

	data, err := linuxTool{tool}.readPNG(t.Context())
	require.NoError(t, err)
	assert.Equal(t, png, data)
	assert.Equal(t, 1, tool.probes)
	assert.Equal(t, 1, tool.reads)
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
