// Package clipboard serves on-demand host clipboard images to devboxes.
package clipboard

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"golang.org/x/sync/errgroup"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/pidfile"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
)

const readTimeout = 5 * time.Second

// A reader reports an empty or non-image clipboard as false or nil, without an error.
type reader interface {
	// HasImage checks the advertised formats without fetching image bytes.
	HasImage(ctx context.Context) (bool, error)
	// ReadPNG can return nil even after HasImage succeeds — the clipboard may have changed.
	ReadPNG(ctx context.Context) ([]byte, error)
}

type routes struct {
	reader reader
	slots  chan struct{}
}

func newRoutes(reader reader) routes { return routes{reader: reader, slots: make(chan struct{}, 4)} }

func (rs routes) limitRead(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
		defer cancel()
		select {
		case rs.slots <- struct{}{}:
			defer func() { <-rs.slots }()
			next.ServeHTTP(w, r.WithContext(ctx))
		case <-ctx.Done():
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
}

func (rs routes) router() http.Handler {
	mux := chi.NewRouter()
	mux.Use(middleware.SetHeader("Cache-Control", "no-store"))
	mux.Get("/healthz", rs.healthz)

	reads := mux.With(rs.limitRead)
	reads.Get("/clipboard", rs.getClipboard)
	reads.Head("/clipboard", rs.headClipboard)

	mux.NotFound(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	return mux
}

// Serve runs the host clipboard server in the foreground.
func Serve(ctx context.Context) error {
	pid, err := pidfile.Hold(serverPIDFile())
	if err != nil {
		return err
	}
	defer log.Defer("close clipboard PID file", pid.Close)

	listeners, err := dock.ListenHost(ctx, pkginfo.ClipboardPort)
	if err != nil {
		return err
	}

	server := &http.Server{
		Handler:           newRoutes(toolReader{toolForOS()}).router(),
		ReadTimeout:       readTimeout,
		ReadHeaderTimeout: readTimeout,
		WriteTimeout:      2 * readTimeout,
		IdleTimeout:       30 * time.Second,
	}
	group, ctx := errgroup.WithContext(ctx)
	stop := context.AfterFunc(ctx, func() { log.WarnErr("close clipboard server", server.Close()) })
	defer stop()
	for _, listener := range listeners {
		group.Go(klean.SwallowErr(func() error { return server.Serve(listener) }, http.ErrServerClosed))
	}
	return group.Wait()
}
