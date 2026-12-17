package clipboard

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/pidfile"
	"github.com/s12chung/ccbox/pkg/util/tokenfile"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

func TestRoutes_SharedLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan string, 8)
		release := make(chan struct{})
		h := newRoutes(fixture{onCall: func(_ context.Context, method string) {
			started <- method
			<-release
		}}, "fixture").router()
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
	pid, err := pidfile.Hold(serverPIDFile())
	require.NoError(t, err)
	defer func() { require.NoError(t, pid.Close()) }()
	listeners, err := dock.ListenHost(t.Context(), pkginfo.ClipboardPort)
	require.NoError(t, err)
	f.serve(t, listeners...)
}

const fixedPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func fixedPNG(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(fixedPNGBase64)
	require.NoError(t, err)
	return data
}

func fixtureToken(t *testing.T) string {
	t.Helper()
	token, lock, err := tokenfile.Hold(TokenPath())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, lock.Release()) })
	return token
}

type fixture struct {
	data   []byte
	err    error
	onCall func(context.Context, string)
}

func (f fixture) serve(t *testing.T, listeners ...net.Listener) {
	t.Helper()
	server := &http.Server{Handler: newRoutes(f, fixtureToken(t)).router(), ReadHeaderTimeout: readTimeout}
	var group errgroup.Group
	for _, listener := range listeners {
		group.Go(func() error { return server.Serve(listener) })
	}
	require.NoError(t, group.Wait())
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
