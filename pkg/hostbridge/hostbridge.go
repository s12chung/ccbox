// Package hostbridge serves authenticated host capabilities to devboxes.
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

	"github.com/s12chung/ccbox/pkg/hostbridge/imageclipboard"
	"github.com/s12chung/ccbox/pkg/hostbridge/urihandling"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/pidfile"
	"github.com/s12chung/ccbox/pkg/util/tokenfile"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/flock"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

type capabilityMap map[capability]func(chi.Router)

func (m capabilityMap) allTokensHeld() bool {
	for name := range m {
		if !flock.Held(name.tokenPath()) {
			return false
		}
	}
	return true
}

var allCapMap = capabilityMap{
	ImageClipboard: imageclipboard.NewRoutes().SetRoutes,
	URIHandling:    urihandling.NewRoutes().SetRoutes,
}

type routeGroup struct {
	capability    capability
	setRoutes     func(chi.Router)
	slots         chan struct{}
	authorization []byte
}

func newRouteGroup(c capability, setRoutes func(chi.Router)) (routeGroup, func() error, error) {
	token, lock, err := tokenfile.Hold(c.tokenPath())
	if err != nil {
		return routeGroup{}, nil, fmt.Errorf("prepare %s token: %w", c, err)
	}
	return routeGroup{
		capability:    c,
		setRoutes:     setRoutes,
		slots:         make(chan struct{}, 4),
		authorization: []byte("Bearer " + token),
	}, lock.Release, nil
}

const healthzReady = "ccbox-hostbridge-ready"

func healthz(w http.ResponseWriter, _ *http.Request) {
	_, err := w.Write([]byte(healthzReady))
	log.WarnErr("write host bridge health", err)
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

const requestTimeout = 5 * time.Second

func (g routeGroup) limitRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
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

func router(groups ...routeGroup) http.Handler {
	mux := chi.NewRouter()
	mux.Use(middleware.SetHeader("Cache-Control", "no-store"))
	mux.Get("/healthz", healthz)
	for _, g := range groups {
		mux.Route("/"+string(g.capability), func(r chi.Router) {
			r.Use(g.authenticate, g.limitRequests)
			g.setRoutes(r)
		})
	}

	mux.NotFound(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	return mux
}

// Serve runs the host bridge in the foreground.
func Serve(ctx context.Context) error {
	pid, err := pidfile.Hold(serverPIDFile())
	if err != nil {
		return err
	}
	defer log.Defer("close host bridge PID file", pid.Close)

	var clean klean.Joiner
	defer log.Defer("release host bridge tokens", clean.Run)
	groups := make([]routeGroup, 0, len(allCapMap))
	for name, setRoutes := range allCapMap {
		g, release, err := newRouteGroup(name, setRoutes)
		if err != nil {
			return err
		}
		clean.Push("release "+string(name)+" token", release)
		groups = append(groups, g)
	}

	server := &http.Server{
		Handler:           router(groups...),
		ReadTimeout:       requestTimeout,
		ReadHeaderTimeout: requestTimeout,
		WriteTimeout:      2 * requestTimeout,
		IdleTimeout:       30 * time.Second,
	}
	listeners, err := dock.ListenHost(ctx, pkginfo.HostBridgePort)
	if err != nil {
		return err
	}
	group, ctx := errgroup.WithContext(ctx)
	stop := context.AfterFunc(ctx, func() { log.WarnErr("close host bridge", server.Close()) })
	defer stop()
	for _, listener := range listeners {
		group.Go(klean.SwallowErr(func() error { return server.Serve(listener) }, http.ErrServerClosed))
	}
	return group.Wait()
}
