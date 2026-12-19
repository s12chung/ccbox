package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/dmap"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/log"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

func TestReloadProxies(t *testing.T) {
	testutil.Home(t)
	headless := cfg.Config{CLIRef: "pi@latest", Proxy: &cfg.Proxy{Allowlist: []string{cfg.SetHarnessAlias}}}
	vnc := headless
	vnc.VNC = &cfg.VNC{GUIAppRef: new("zcode@latest")}

	var out bytes.Buffer
	defer log.SwapInfoWriter(&out)()
	require.NoError(t, reloadProxies(&vnc))

	for _, variant := range []*cfg.Config{&headless, &vnc} {
		proxy := dmap.NewProxyMap(variant)
		assert.Contains(t, out.String(), proxy.DevboxName()+":")

		changed, err := proxy.Refresh()
		require.NoError(t, err)
		assert.Empty(t, changed, "refreshing %s again should produce no diff", proxy.DevboxName())
	}
}
