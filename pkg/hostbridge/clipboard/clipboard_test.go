package clipboard

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/hostbridge"
)

// Run on the host with CCBOX_CLIPBOARD_FIXTURE=png go test -run '^TestFixture$' -timeout 0 -v ./pkg/hostbridge/clipboard.
func TestFixture(t *testing.T) {
	var f fixture
	switch os.Getenv("CCBOX_CLIPBOARD_FIXTURE") {
	case "":
		t.Skip("manual foreground server")
	case "png":
		f.data = fixedPNG(t)
	case "empty":
	case "error":
		f.err = errors.New("fixture failure")
	default:
		t.Fatal("expected png, empty or error")
	}
	require.NoError(t, hostbridge.Serve(t.Context(), Routes{reader: f}.SetRoutes))
}

const fixedPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func fixedPNG(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(fixedPNGBase64)
	require.NoError(t, err)
	return data
}

type fixture struct {
	data   []byte
	err    error
	onCall func(context.Context, string)
}

func (f fixture) HasImage(ctx context.Context) (bool, error) {
	if f.onCall != nil {
		f.onCall(ctx, "HasImage")
	}
	return f.data != nil, f.err
}

func (f fixture) ReadPNG(ctx context.Context) ([]byte, error) {
	if f.onCall != nil {
		f.onCall(ctx, "ReadPNG")
	}
	return f.data, f.err
}

func TestRoutes_Image(t *testing.T) {
	png := fixedPNG(t)
	failure := errors.New("reader failure")
	for _, tc := range []struct {
		name, method string
		reader       fixture
		status       int
		call         string
		body         []byte
	}{
		{"read", "GET", fixture{data: png}, 200, "ReadPNG", png},
		{"empty read", "GET", fixture{}, 204, "ReadPNG", nil},
		{"failed read", "GET", fixture{err: failure}, 500, "ReadPNG", nil},
		{"probe", "HEAD", fixture{data: png}, 200, "HasImage", nil},
		{"empty probe", "HEAD", fixture{}, 204, "HasImage", nil},
		{"failed probe", "HEAD", fixture{err: failure}, 500, "HasImage", nil},
		{"unsupported", "POST", fixture{}, 405, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls string
			tc.reader.onCall = func(_ context.Context, method string) { calls += method }
			mux := chi.NewRouter()
			Routes{reader: tc.reader}.SetRoutes(mux)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tc.method, "/clipboard", nil))
			assert.Equal(t, tc.call, calls)
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.body, w.Body.Bytes())
			if tc.status == http.StatusOK {
				assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
			}
		})
	}
}
