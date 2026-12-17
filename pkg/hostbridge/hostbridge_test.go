package hostbridge

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
)

func fakeRoutes(handler http.HandlerFunc) func(chi.Router) {
	return func(r chi.Router) {
		r.Get("/clipboard", handler)
		r.Head("/clipboard", handler)
	}
}

func TestRoutes_Healthz(t *testing.T) {
	group := newRouteGroup(fakeRoutes(func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected clipboard access")
	}), "fixture")
	h := group.router()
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

func TestRoutes_Unauthorized(t *testing.T) {
	h := newRouteGroup(fakeRoutes(func(http.ResponseWriter, *http.Request) {
		t.Error("unauthorized clipboard access")
	}), "fixture").router()

	for _, method := range []string{"HEAD", "GET"} {
		for _, headers := range [][]string{nil, {"Bearer invalid"}, {"Basic fixture"}, {"Bearer fixture", "Bearer invalid"}} {
			r := httptest.NewRequestWithContext(t.Context(), method, "/clipboard", nil)
			r.Header["Authorization"] = headers

			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.Equal(t, "Bearer", w.Header().Get("WWW-Authenticate"))
			assert.Empty(t, w.Body.Bytes())
		}
	}
}

func authorizedRequest(t *testing.T, method string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, "/clipboard", nil)
	r.Header.Set("Authorization", "Bearer fixture")
	return r
}

func TestRoutes_SharedLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan string, 8)
		release := make(chan struct{})
		h := newRouteGroup(fakeRoutes(func(_ http.ResponseWriter, r *http.Request) {
			_, ok := r.Context().Deadline()
			assert.True(t, ok)
			started <- r.Method
			<-release
		}), "fixture").router()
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

func TestRoutes_Timeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		group := newRouteGroup(fakeRoutes(func(http.ResponseWriter, *http.Request) {
			t.Error("unexpected clipboard access")
		}), "fixture")
		for range 4 {
			group.slots <- struct{}{}
		}
		w := httptest.NewRecorder()
		start := time.Now()
		group.router().ServeHTTP(w, authorizedRequest(t, "GET"))
		assert.Equal(t, 5*time.Second, time.Since(start))
		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}
