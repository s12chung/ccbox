package xclip

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/hostbridge"
)

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		args string
		want hostbridge.Command
	}{
		{"-selection clipboard -o -t TARGETS", listFormatsCmd{}},
		{"-selection clipboard -t TARGETS -o", listFormatsCmd{}},
		{"-selection clipboard -o -t image/png", readPNGCmd{}},
		{"-selection clipboard -t image/png -o", readPNGCmd{}},
		{"-t image/png -o -selection clipboard", readPNGCmd{}},
	} {
		t.Run(tt.args, func(t *testing.T) {
			command, err := Parse(strings.Fields(tt.args))
			require.NoError(t, err)
			assert.IsType(t, tt.want, command)
		})
	}
}

func TestParse_Unsupported(t *testing.T) {
	for _, args := range []string{
		"-o -t TARGETS",
		"-selection primary -o -t TARGETS",
		"-selection clipboard -t image/png",
		"-selection clipboard -o",
		"-selection clipboard -o -t text/plain",
		"-selection clipboard -o -t image/jpeg",
		"-selection clipboard -o -t TARGETS -i",
		"-selection clipboard -o -t TARGETS extra",
	} {
		t.Run(args, func(t *testing.T) {
			command, err := Parse(strings.Fields(args))
			require.Error(t, err)
			assert.Nil(t, command)
		})
	}
}

func TestListFormatsCmd_Run(t *testing.T) {
	serveImageClipboardFixture(t, http.MethodHead, "image/png", nil)
	got, err := listFormatsCmd{}.Run(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "image/png\n", string(got))
}

func TestListFormatsCmd_Run_WrongFormat(t *testing.T) {
	serveImageClipboardFixture(t, http.MethodHead, "text/plain", nil)
	got, err := listFormatsCmd{}.Run(t.Context())
	require.ErrorContains(t, err, "no clipboard PNG")
	assert.Nil(t, got)
}

func TestReadPNGCmd_Run(t *testing.T) {
	data := fixturePNG(t)
	serveImageClipboardFixture(t, http.MethodGet, "image/png", data)
	got, err := readPNGCmd{}.Run(t.Context())
	require.NoError(t, err)
	assert.Equal(t, data, got)
}

func TestReadPNGCmd_Run_InvalidPNG(t *testing.T) {
	for _, tt := range []struct {
		name    string
		body    []byte
		wantErr string
	}{
		{"malformed", []byte("not an image"), "invalid"},
		{"oversized", make([]byte, maxPNGBytes+1), "response body exceeds"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			serveImageClipboardFixture(t, http.MethodGet, "image/png", tt.body)
			got, err := readPNGCmd{}.Run(t.Context())
			require.ErrorContains(t, err, tt.wantErr)
			assert.Nil(t, got)
		})
	}
}

func serveImageClipboardFixture(t *testing.T, method, mime string, body []byte) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, method, r.Method)
		assert.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
		assert.Equal(t, "/image-clipboard", r.URL.Path)
		w.Header().Set("Content-Type", mime)
		if body != nil {
			_, err := w.Write(body)
			assert.NoError(t, err)
		}
	}))
	t.Cleanup(s.Close)

	old := client
	t.Cleanup(func() { client = old })
	client = &hostbridge.Client{Capability: old.Capability, BaseURL: s.URL, Mount: t.TempDir()}
	require.NoError(t, os.Mkdir(client.Mount+"/image-clipboard", 0o700))
	require.NoError(t, os.WriteFile(client.Mount+"/image-clipboard/token", []byte("fixture"), 0o600))
}

func fixturePNG(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	require.NoError(t, err)
	return data
}
