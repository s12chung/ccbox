package imageclipboard

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"image/png"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

//go:embed testdata/pasteboard.js
var fixtureJS string

func TestPasteboard_HasImage(t *testing.T) {
	for _, tc := range []struct {
		fixture  string
		hasImage bool
	}{
		{"Empty", false},
		{"Text", false},
		{"File", false},
		{"PNG", true},
		{"PreferPNG", true},
		{"TIFF", true},
		{"EmptyPNGWithTIFF", true},
		{"MalformedPNG", true},
		{"MalformedTIFF", true},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			r := toolReader{privatePasteboard(t, tc.fixture)}
			hasImage, err := r.HasImage(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tc.hasImage, hasImage)
		})
	}
}

func TestPasteboard_HasImage_Canceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	hasImage, err := toolReader{privatePasteboard(t, "PNG")}.HasImage(ctx)
	require.ErrorIs(t, err, context.Canceled)
	assert.False(t, hasImage)
}

func TestPasteboard_ReadPNG_NoImage(t *testing.T) {
	for _, fixture := range []string{"Empty", "Text", "File"} {
		t.Run(fixture, func(t *testing.T) {
			data, err := toolReader{privatePasteboard(t, fixture)}.ReadPNG(t.Context())
			require.NoError(t, err)
			assert.Nil(t, data)
		})
	}
}

func TestPasteboard_ReadPNG_PreservesPNG(t *testing.T) {
	for _, fixture := range []string{"PNG", "PreferPNG"} {
		t.Run(fixture, func(t *testing.T) {
			data, err := toolReader{privatePasteboard(t, fixture)}.ReadPNG(t.Context())
			require.NoError(t, err)
			assert.Equal(t, fixedPNG(t), data)
		})
	}
}

func TestPasteboard_ReadPNG_ConvertsTIFF(t *testing.T) {
	for _, fixture := range []string{"TIFF", "EmptyPNGWithTIFF"} {
		t.Run(fixture, func(t *testing.T) {
			data, err := toolReader{privatePasteboard(t, fixture)}.ReadPNG(t.Context())
			require.NoError(t, err)

			img, err := png.Decode(bytes.NewReader(data))
			require.NoError(t, err)
			assert.Equal(t, 1, img.Bounds().Dx())
			assert.Equal(t, 1, img.Bounds().Dy())
		})
	}
}

func TestPasteboard_ReadPNG_Invalid(t *testing.T) {
	for _, fixture := range []string{"MalformedPNG", "MalformedTIFF"} {
		t.Run(fixture, func(t *testing.T) {
			data, err := toolReader{privatePasteboard(t, fixture)}.ReadPNG(t.Context())
			require.Error(t, err)
			assert.Nil(t, data)
		})
	}
}

func TestPasteboard_ReadPNG_SizeLimit(t *testing.T) {
	for _, fixture := range []string{"PNG", "TIFF"} {
		t.Run(fixture, func(t *testing.T) {
			p := privatePasteboard(t, fixture)
			data, err := toolReader{p}.ReadPNG(t.Context())
			require.NoError(t, err)
			require.NotEmpty(t, data)

			p.maxBytes = 1
			data, err = toolReader{p}.ReadPNG(t.Context())
			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr)
			assert.Contains(t, string(exitErr.Stderr), "Clipboard image too large")
			assert.Nil(t, data)
		})
	}
}

func TestPasteboard_ReadPNG_DeadlineExceeded(t *testing.T) {
	r := toolReader{privatePasteboard(t, "PNG")}
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()

	data, err := r.ReadPNG(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Nil(t, data)
}

func privatePasteboard(t *testing.T, fixture string) pasteboard {
	t.Helper()
	p, ok := toolForOS().(pasteboard)
	require.True(t, ok)
	p.name = "ccbox-test-" + rand.Text()
	t.Cleanup(func() {
		_, err := runJXA(context.Background(), fixtureJS, p.name, "Release")
		require.NoError(t, err)
	})

	name, err := runJXA(t.Context(), fixtureJS, p.name, fixture, fixedPNGBase64)
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		t.Fatalf("publish %s: %s", fixture, exitErr.Stderr)
	}
	require.NoError(t, err)
	require.Equal(t, p.name, string(bytes.TrimSpace(name)))
	return p
}
