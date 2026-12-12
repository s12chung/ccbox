package clipboard

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRoutes_Health(t *testing.T) {
	rs := newRoutes(fixture{err: errors.New("unavailable"), onCall: func(context.Context, string) {
		t.Error("unexpected clipboard access")
	}})
	h := rs.router()
	for _, tc := range []struct {
		name         string
		method, path string
		status       int
		body         string
	}{
		{"ready", "GET", "/healthz", 200, "ccbox-clipboard-ready"},
		{"wrong method", "HEAD", "/healthz", 405, ""},
		{"unknown", "GET", "/other", 404, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil))
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.body, w.Body.String())
			assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		})
	}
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
			tc.reader.onCall = func(ctx context.Context, method string) {
				_, ok := ctx.Deadline()
				assert.True(t, ok)
				calls += method
			}
			w := httptest.NewRecorder()
			newRoutes(tc.reader).router().ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tc.method, "/clipboard", nil))
			assert.Equal(t, tc.call, calls)
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			assert.Equal(t, tc.body, w.Body.Bytes())
			if tc.status == http.StatusOK {
				assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
			}
		})
	}
}
