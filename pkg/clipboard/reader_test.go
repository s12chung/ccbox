package clipboard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolReader_HasImage(t *testing.T) {
	for _, tc := range []struct {
		name, formats string
		want          bool
	}{
		{"Empty", "", false},
		{"TextOnly", "text/plain\n", false},
		{"SimilarFormats", "image/png-extra\nx image/png \n", false},
		{"PNG", "image/png", true},
		{"MultipleFormats", "text/plain\nimage/png\nimage/jpeg\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{formats: tc.formats}
			r := toolReader{tool}

			ok, err := r.HasImage(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tc.want, ok)
			assert.Zero(t, tool.reads)
		})
	}
}

func TestToolReader_ReadPNG_SkipsUnavailableImage(t *testing.T) {
	for _, tc := range []struct {
		name, formats string
		err           error
	}{
		{"TextOnly", "text/plain", nil},
		{"FailedProbeWithPartialOutput", pngFormat, errors.New("probe failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{formats: tc.formats, probeErr: tc.err}

			data, err := toolReader{tool}.ReadPNG(t.Context())
			require.ErrorIs(t, err, tc.err)
			assert.Nil(t, data)
			assert.Zero(t, tool.reads)
		})
	}
}

func TestToolReader_ReadPNG_ReadsOnce(t *testing.T) {
	tool := &fakeTool{formats: pngFormat}

	data, err := toolReader{tool}.ReadPNG(t.Context())
	require.NoError(t, err)
	assert.Nil(t, data)
	assert.Equal(t, 1, tool.reads)
}

func TestToolReader_ReadPNG(t *testing.T) {
	png := fixedPNG(t)
	for _, tc := range []struct {
		name string
		data []byte
		err  error
	}{
		{"Valid", png, nil},
		{"EmptyOutput", []byte{}, nil},
		{"TrailingData", append(png, '\n'), nil},
		{"JustReturnsToolData", png, errors.New("read failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &fakeTool{formats: pngFormat, data: tc.data, readErr: tc.err}

			data, err := toolReader{tool}.ReadPNG(t.Context())
			switch {
			case tc.err != nil:
				require.ErrorIs(t, err, tc.err)
				assert.Nil(t, data)
			case tc.name == "Valid":
				require.NoError(t, err)
				assert.Equal(t, png, data)
			default:
				require.Error(t, err)
				assert.Nil(t, data)
			}
		})
	}
}

type fakeTool struct {
	formats  string
	probeErr error

	data    []byte
	readErr error
	reads   int
}

func (t *fakeTool) listFormats(context.Context) ([]byte, error) {
	return []byte(t.formats), t.probeErr
}

func (t *fakeTool) readPNG(context.Context) ([]byte, error) {
	t.reads++
	return t.data, t.readErr
}

func TestRun_PreservesBinaryOutput(t *testing.T) {
	data, err := run(t.Context(), "sh", "-c", `printf '\211PNG\r\n\032\n\000'`)
	require.NoError(t, err)
	assert.Equal(t, []byte("\x89PNG\r\n\x1a\n\x00"), data)
}

func TestRun_Context_Errors(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := run(ctx, "/bin/sleep", "30")
	require.ErrorIs(t, err, context.Canceled)

	ctx, cancel = context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = run(ctx, "/bin/sleep", "30")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
