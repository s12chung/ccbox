package hostbridge

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

func fakeRoutes(path string, handler http.HandlerFunc) func(chi.Router) {
	return func(r chi.Router) {
		r.Get(path, handler)
		r.Head(path, handler)
	}
}

func fakeGroup(c capability, token string, handler http.HandlerFunc) routeGroup {
	return routeGroup{
		capability:    c,
		setRoutes:     fakeRoutes("/probe", handler),
		slots:         make(chan struct{}, 4),
		authorization: []byte("Bearer " + token),
	}
}

func TestRouter_Healthz(t *testing.T) {
	h := router(fakeGroup("test", "fixture", func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected capability access")
	}))
	for _, tc := range []struct {
		name         string
		method, path string
		status       int
		body         string
	}{
		{"ready", "GET", "/healthz", 200, "ccbox-hostbridge-ready"},
		{"wrong method", "HEAD", "/healthz", 405, ""},
		{"unknown", "GET", "/other", 404, ""},
		{"unprefixed", "GET", "/probe", 404, ""},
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

func TestRouter_Unauthorized(t *testing.T) {
	unexpected := func(http.ResponseWriter, *http.Request) { t.Error("unauthorized capability access") }
	h := router(fakeGroup("test", "fixture", unexpected), fakeGroup("other", "other", unexpected))

	for _, method := range []string{"HEAD", "GET"} {
		for _, headers := range [][]string{
			nil,
			{"Bearer invalid"},
			{"Bearer other"},
			{"Basic fixture"},
			{"Bearer fixture", "Bearer fixture"},
			{"Bearer fixture", "Bearer other"},
			{"Bearer other", "Bearer fixture"},
		} {
			body := strings.NewReader("unread")
			r := httptest.NewRequestWithContext(t.Context(), method, "/test/probe", body)
			r.Header["Authorization"] = headers

			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.Equal(t, len("unread"), body.Len())
			assert.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
			assert.Empty(t, w.Body.Bytes())
			assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		}
	}
}

// Expect 400 for an empty URI and 405 for an image clipboard POST, not 404 for a missing route.
func TestRouter_CapabilitiesFound(t *testing.T) {
	testutil.Home(t)
	group := func(c capability) routeGroup {
		t.Helper()
		g, release, err := newRouteGroup(c, allCapMap[c])
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, release()) })
		return g
	}

	imageClipboard, uri := group(ImageClipboard), group(URIHandling)
	r := router(imageClipboard, uri)
	status := func(method, path string, auth []byte) int {
		req := httptest.NewRequestWithContext(t.Context(), method, path, nil)
		req.Header.Set("Authorization", string(auth))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	assert.Equal(t, http.StatusBadRequest, status("POST", "/uri-handling", uri.authorization))
	assert.Equal(t, http.StatusMethodNotAllowed, status("POST", "/image-clipboard", imageClipboard.authorization))
	assert.Equal(t, http.StatusUnauthorized, status("POST", "/uri-handling", imageClipboard.authorization))
	assert.Equal(t, http.StatusUnauthorized, status("GET", "/image-clipboard", uri.authorization))
}

func authorizedRequest(t *testing.T, method string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, "/test/probe", nil)
	r.Header.Set("Authorization", "Bearer fixture")
	return r
}

func TestRouter_SharedLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan string, 8)
		release := make(chan struct{})
		h := router(fakeGroup("test", "fixture", func(_ http.ResponseWriter, r *http.Request) {
			_, ok := r.Context().Deadline()
			assert.True(t, ok)
			started <- r.Method
			<-release
		}))
		for _, method := range []string{"HEAD", "GET"} {
			for range 4 {
				go h.ServeHTTP(httptest.NewRecorder(), authorizedRequest(t, method))
			}
		}
		synctest.Wait()
		assert.Len(t, started, 4)
		close(release)
		synctest.Wait()
		assert.Len(t, started, 8)
	})
}

func TestRouter_Timeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
		group := fakeGroup("test", "fixture", ok)

		h := router(group, fakeGroup("other", "other", ok))
		for range 4 {
			group.slots <- struct{}{}
		}

		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), "GET", "/other/probe", nil)
		r.Header.Set("Authorization", "Bearer other")
		h.ServeHTTP(w, r)
		assert.Equal(t, http.StatusNoContent, w.Code)

		w = httptest.NewRecorder()
		start := time.Now()
		h.ServeHTTP(w, authorizedRequest(t, "GET"))
		assert.Equal(t, 5*time.Second, time.Since(start))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

// Run on the host with CCBOX_IMAGE_CLIPBOARD_FIXTURE=png go test -run '^TestImageClipboardFixture$' -timeout 0 -v ./pkg/hostbridge.
func TestImageClipboardFixture(t *testing.T) {
	var handler http.HandlerFunc
	switch os.Getenv("CCBOX_IMAGE_CLIPBOARD_FIXTURE") {
	case "":
		t.Skip("manual foreground server")
	case "png":
		handler = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			if r.Method == http.MethodGet {
				_, err := w.Write(fixedPNG(t))
				assert.NoError(t, err)
			}
		}
	case "empty":
		handler = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	case "error":
		handler = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }
	default:
		t.Fatal("expected png, empty or error")
	}
	original := allCapMap[ImageClipboard]
	t.Cleanup(func() { allCapMap[ImageClipboard] = original })
	allCapMap[ImageClipboard] = fakeRoutes("/", handler)
	require.NoError(t, Serve(t.Context()))
}

func fixedPNG(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	require.NoError(t, err)
	return data
}
