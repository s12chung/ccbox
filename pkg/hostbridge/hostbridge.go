// Package hostbridge serves authenticated host routes to devboxes.
package hostbridge

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"golang.org/x/sync/errgroup"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/pidfile"
	"github.com/s12chung/ccbox/pkg/util/tokenfile"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

type routeGroup struct {
	setRoutes     func(chi.Router)
	slots         chan struct{}
	authorization []byte
}

func newRouteGroup(setRoutes func(chi.Router), token string) routeGroup {
	return routeGroup{setRoutes: setRoutes, slots: make(chan struct{}, 4), authorization: []byte("Bearer " + token)}
}

const healthzReady = "ccbox-clipboard-ready"

func healthz(w http.ResponseWriter, _ *http.Request) {
	_, err := w.Write([]byte(healthzReady))
	log.WarnErr("write clipboard health", err)
}

func (g routeGroup) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("Authorization")
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), g.authorization) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

const readTimeout = 5 * time.Second

func (g routeGroup) limitRead(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
		defer cancel()
		select {
		case g.slots <- struct{}{}:
			defer func() { <-g.slots }()
			next.ServeHTTP(w, r.WithContext(ctx))
		case <-ctx.Done():
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
}

func (g routeGroup) router() http.Handler {
	mux := chi.NewRouter()
	mux.Use(middleware.SetHeader("Cache-Control", "no-store"))
	mux.Get("/healthz", healthz)
	g.setRoutes(mux.With(g.authenticate, g.limitRead))

	mux.NotFound(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	return mux
}

// Serve runs the host clipboard server in the foreground.
func Serve(ctx context.Context, setRoutes func(chi.Router)) error {
	pid, err := pidfile.Hold(serverPIDFile())
	if err != nil {
		return err
	}
	defer log.Defer("close clipboard PID file", pid.Close)

	token, lock, err := tokenfile.Hold(TokenPath())
	if err != nil {
		return fmt.Errorf("prepare clipboard token: %w", err)
	}
	defer log.Defer("release clipboard token", lock.Release)

	server := &http.Server{
		Handler:           newRouteGroup(setRoutes, token).router(),
		ReadTimeout:       readTimeout,
		ReadHeaderTimeout: readTimeout,
		WriteTimeout:      2 * readTimeout,
		IdleTimeout:       30 * time.Second,
	}
	listeners, err := dock.ListenHost(ctx, pkginfo.ClipboardPort)
	if err != nil {
		return err
	}
	group, ctx := errgroup.WithContext(ctx)
	stop := context.AfterFunc(ctx, func() { log.WarnErr("close clipboard server", server.Close()) })
	defer stop()
	for _, listener := range listeners {
		group.Go(klean.SwallowErr(func() error { return server.Serve(listener) }, http.ErrServerClosed))
	}
	return group.Wait()
}
