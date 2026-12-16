package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/s12chung/firm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/firmrule"
	"github.com/s12chung/ccbox/pkg/models/cli/clitmpl"
	"github.com/s12chung/ccbox/pkg/models/modelset"
	"github.com/s12chung/ccbox/pkg/models/provider"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/must"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/testutil"
)

func TestMain(m *testing.M) {
	// ignore any user clis on this machine: tests pin the embedded set
	embedClis := must.Get(wrapTreeLoad(clitmpl.Load(clitmpl.EmbedTree(), parseCLI)))
	all = make(map[string]CLI, len(embedClis))
	for _, c := range embedClis {
		all[c.Name] = c
	}
	os.Exit(m.Run())
}

var builtInNames = []string{"antigravity", "claude", "codex", "opencode", "pi"}

func TestNames(t *testing.T) {
	assert.Equal(t, builtInNames, Names())
}

func TestUserConfigDir(t *testing.T) {
	dir := resetAll(t)
	testutil.FakeHome(t, "/home/me")
	assert.Equal(t, "/home/me/.ccbox/harness-config/claude", UserConfigDir("claude"))

	writeUserCli(t, dir, "mycli", userCliYAML, nil)
	all = mustLoadAll()
	assert.Equal(t, "/home/me/.ccbox/harness-config/mycli", UserConfigDir("mycli"))
}

// resetAll redirects the user clis tree to a fresh temp dir, restoring the swapped
// globals afterwards; it returns the temp tree's root.
func resetAll(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	savedAll := all
	t.Cleanup(func() {
		all = savedAll
		modelset.SetUserConfigDir(userdir.ConfigDir()) // tests are the only setters
	})
	modelset.SetUserConfigDir(dir)
	return dir
}

const userCliYAML = "npm:\n  package: mycli\n\nconfig_dir: \".mycli\"\n\n" +
	"cmd: \"mycli\"\n\nsetup:\n  proxied:\n    allow_domains:\n      - mycli.dev\n"

// writeUserCli writes a user cli at dir/clis/<name> like the embedded clis tree:
// CLI.yaml plus optional config files under config/.
func writeUserCli(t *testing.T, dir, name, yamlBody string, configFiles map[string]string) {
	t.Helper()
	root := filepath.Join(dir, "clis", name)
	require.NoError(t, os.MkdirAll(root, osutil.Dir))
	require.NoError(t, os.WriteFile(filepath.Join(root, "CLI.yaml"), []byte(yamlBody), osutil.File))
	for p, body := range configFiles {
		dest := filepath.Join(root, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(dest), osutil.Dir))
		require.NoError(t, os.WriteFile(dest, []byte(body), osutil.File))
	}
}

func TestLoadUser(t *testing.T) {
	t.Run("merges valid clis into All, in name order", func(t *testing.T) {
		dir := resetAll(t)
		writeUserCli(t, dir, "mycli", userCliYAML, nil)
		all = mustLoadAll()

		assert.Equal(t, []string{"antigravity", "claude", "codex", "mycli", "opencode", "pi"}, Names())

		c, ok := lookup("mycli")
		require.True(t, ok)
		assert.Equal(t, ".mycli", c.ConfigDir)
		assert.Equal(t, []string{"mycli.dev"}, c.Setup.Proxied.AllowDomains)
		assert.True(t, c.IsUserDefined())
		assert.False(t, MustFor("pi").IsUserDefined())
	})

	t.Run("missing dir loads nothing", func(t *testing.T) {
		resetAll(t)
		all = mustLoadAll()
		assert.Equal(t, builtInNames, Names())
	})

	t.Run("skips bad clis with a warning", func(t *testing.T) {
		for _, tt := range []struct {
			name    string
			body    string
			configs map[string]string
		}{
			{name: "mycli", body: userCliYAML}, // sanity: a good cli does merge
			{name: "bad", body: "bogus: true\n"},
			{name: "dual", body: "npm:\n  package: x\nhttp:\n  url: y\n"},
			{name: "filecfg", body: userCliYAML, configs: map[string]string{"config": "junk"}}, // seed config is a file
		} {
			t.Run(tt.name, func(t *testing.T) { testLoadUserSkips(t, tt.name, tt.body, tt.configs) })
		}
	})

	// provider.Load() precedes cli.Load() (cmd.root): a user cli may alias user providers
	t.Run("user provider aliases validate in allow_domains", func(t *testing.T) {
		dir := resetAll(t)
		writeUserCli(t, dir, "mycli", userCliYAML+"      - ccbox-myprovider-provider\n", nil)
		resetUserProviders(t, dir)

		all = mustLoadAll()
		assert.Equal(t, []string{"mycli.dev", "ccbox-myprovider-provider"}, MustFor("mycli").Setup.Proxied.AllowDomains)
	})
}

// resetUserProviders points the user providers at dir/providers, writes a myprovider
// there and loads it — restoring the bare built-ins afterwards, so no state leaks.
func resetUserProviders(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() {
		modelset.SetUserConfigDir(t.TempDir())
		provider.Load()
	})
	modelset.SetUserConfigDir(dir)
	require.NoError(t, os.MkdirAll(provider.Set().UserDir(), osutil.Dir))
	require.NoError(t, os.WriteFile(filepath.Join(provider.Set().UserDir(), "myprovider.yaml"), []byte("domains: [api.myprovider.dev]\n"), osutil.File))
	provider.Load()
}

func TestLoadUser_OverridesEmbedded(t *testing.T) {
	dir := resetAll(t)
	writeUserCli(t, dir, "pi", userCliYAML, nil)
	all = mustLoadAll()

	// map keys are unique: the user cli replaces the embedded one, not appends to it
	assert.Equal(t, builtInNames, Names())

	got, ok := lookup("pi")
	require.True(t, ok)
	assert.Equal(t, ".mycli", got.ConfigDir, "the user cli's spec wins")
	assert.Equal(t, []string{"mycli.dev"}, got.Setup.Proxied.AllowDomains)
	assert.True(t, got.IsUserDefined())
}

// testLoadUserSkips loads a single user cli and pins how loading treats it.
func testLoadUserSkips(t *testing.T, name, body string, configs map[string]string) {
	t.Helper()
	dir := resetAll(t)
	writeUserCli(t, dir, name, body, configs)
	all = mustLoadAll()

	switch name {
	case "mycli":
		assert.Contains(t, Names(), "mycli")
		assert.Len(t, all, len(builtInNames)+1)
	default: // skip cases
		assert.Equal(t, builtInNames, Names())
	}
}

// validCliYAML is a valid CLI.yaml, mutated one bad field at a time in parseRejectsTests
const validCliYAML = "npm:\n  package: mycli\nconfig_dir: \".mycli\"\ncmd: \"mycli\"\n"

// TestParseCLI_HTTPDoc loads a jq_schema http source: the selector
// must parse at load, not on first install.
func TestParseCLI_HTTPDoc(t *testing.T) {
	body := "http:\n" +
		"  url: \"https://zcode.z.ai/api/v1/releases/electron/manifest\"\n" +
		"  jq_schema:\n" +
		"    format: yaml\n" +
		"    version: \".version\"\n" +
		"    download_url: \".url\"\n" +
		"config_dir: \".mycli\"\n" +
		"cmd: \"mycli\"\n"

	c, err := parseCLI("mycli", []byte(body), false)
	require.NoError(t, err)
	assert.Equal(t, "yaml", c.HTTP.JQSchema.Format)
	assert.Equal(t, ".version", c.HTTP.JQSchema.Version)
}

func TestParseCLI_Rejects(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		want []string
	}{
		{
			"no install source", "cmd: mycli\n",
			[]string{"CLI.PkgInfo.OneNotNil", "must have exactly one of [Npm HTTP] non-nil, got []"},
		},
		{
			"both install sources", "npm:\n  package: mycli\nhttp:\n  url: https://x\n",
			[]string{"CLI.PkgInfo.OneNotNil", "must have exactly one of [Npm HTTP] non-nil, got [Npm HTTP]"},
		},
		{
			"empty npm package", "npm:\n  package: \"\"\n",
			[]string{"Npm.Package.Match"},
		},
		{
			"bad npm package", "npm:\n  package: \"My CLI\"\n",
			[]string{"Npm.Package.Match"},
		},
		{
			"no download source", "http:\n  url: https://x\n",
			[]string{"HTTP.OneNotNil", "must have exactly one of [DownloadTemplate JQSchema] non-nil, got []"},
		},
		{
			"jq schema on template mode", "http:\n  url: https://x\n  download_template:\n    x64_url: https://x\n    arm64_url: https://x\n" +
				"  jq_schema:\n    format: yaml\n    version: \".version\"\n    download_url: \".url\"\n",
			[]string{"HTTP.OneNotNil", "must have exactly one of [DownloadTemplate JQSchema] non-nil, got [DownloadTemplate JQSchema]"},
		},
		{
			"non-https http url", "http:\n  url: \"ftp://x\"\n  download_template:\n    x64_url: https://x\n    arm64_url: https://x\n",
			[]string{"URL.Match"},
		},
		{
			"non-https download_template", "http:\n  url: https://x\n  download_template:\n    x64_url: \"ftp://x\"\n    arm64_url: https://x\n",
			[]string{"X64URL.Match"},
		},
		{
			"bad jq format", "http:\n  url: https://x\n" +
				"  jq_schema:\n    format: xml\n    version: \".version\"\n    download_url: \".url\"\n",
			[]string{"Format.OneOf"},
		},
		{
			"bad jq selector", "http:\n  url: https://x\n" +
				"  jq_schema:\n    format: yaml\n    version: \".version]\"\n    download_url: \".url\"\n",
			[]string{"JQExpr"},
		},
		{
			"missing cmd", "npm:\n  package: mycli\nconfig_dir: \".mycli\"\n",
			[]string{"Cmd.Present"},
		},
		{
			"absolute config dir", "npm:\n  package: mycli\nconfig_dir: \"/etc/mycli\"\ncmd: \"mycli\"\n",
			[]string{"ConfigDir.Match"},
		},
		{
			"bad env key", validCliYAML + "setup:\n  env:\n    bad-key: \"1\"\n",
			[]string{"Env", "Match"},
		},
		{
			"empty env value", validCliYAML + "setup:\n  env:\n    FOO: \"\"\n",
			[]string{"Env", "Present"},
		},
		{
			"bad allow domain", validCliYAML + "setup:\n  proxied:\n    allow_domains:\n      - \"https://x.dev\"\n",
			[]string{"AllowDomains", "DomainOrAlias"},
		},
		{
			"expansion alias in allow_domains", validCliYAML + "setup:\n  proxied:\n    allow_domains:\n      - ccbox-defaults\n",
			[]string{"AllowDomains", "DomainOrAlias", "is not a domain or one of " + fmt.Sprintf("%v", quoted(provider.Set().Aliases()))},
		},
		{
			"absolute data bind key", validCliYAML + "setup:\n  data_binds:\n    \"/etc/auth.json\": \"{}\"\n",
			[]string{"DataBinds", "Match"},
		},
		{
			"dotdot data bind key", validCliYAML + "setup:\n  data_binds:\n    \"../auth.json\": \"{}\"\n",
			[]string{"DataBinds", "Match"},
		},
		{
			"empty data bind key", validCliYAML + "setup:\n  data_binds:\n    \"\": \"{}\"\n",
			[]string{"DataBinds", "Match"},
		},
		{
			"unknown key", "npm:\n  package: mycli\nbogus: true\n",
			[]string{"field bogus not found"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseCLI("mycli", []byte(tt.body), false)
			require.Error(t, err)
			for _, want := range tt.want {
				assert.ErrorContains(t, err, want)
			}
		})
	}
}

// TestParseCLI_AllowDomainsAliases parses a CLI.yaml whose setup.proxied.allow_domains carry the
// provider aliases: they validate like domains, expanding later at the config layer.
func TestParseCLI_AllowDomainsAliases(t *testing.T) {
	body := validCliYAML + "setup:\n  proxied:\n    allow_domains:\n      - mycli.dev\n      - ccbox-anthropic-provider\n      - ccbox-all-providers\n"

	c, err := parseCLI("mycli", []byte(body), false)
	require.NoError(t, err)
	assert.Equal(t, []string{"mycli.dev", "ccbox-anthropic-provider", "ccbox-all-providers"}, c.Setup.Proxied.AllowDomains)
}

// quoted renders each string like firm's OneOf error does
func quoted(strs []string) []string {
	out := make([]string, 0, len(strs))
	for _, s := range strs {
		out = append(out, strconv.Quote(s))
	}
	return out
}

func TestLookup(t *testing.T) {
	for _, want := range All() {
		got, ok := lookup(want.Name)
		assert.True(t, ok, want.Name)
		assert.Equal(t, want, got)
	}

	got, ok := lookup("emacs")
	assert.False(t, ok, "unknown name")
	assert.Zero(t, got)
}

func TestMust_For(t *testing.T) {
	for _, want := range All() {
		assert.Equal(t, want, MustFor(want.Name))
	}
	assert.PanicsWithValue(t, `cli: unknown cli "emacs"`, func() { MustFor("emacs") })
}

func TestCLI_PkgInfoJSON(t *testing.T) {
	// the CLI_PKGINFO env JSON each CLI's install source renders
	body, err := MustFor("pi").PkgInfoJSON()
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"pi","npm":{"package":"@earendil-works/pi-coding-agent"},"http":null}`, body)

	body, err = MustFor("antigravity").PkgInfoJSON()
	require.NoError(t, err)
	const updaterHost = "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/linux_$goarch.json"
	assert.JSONEq(t, `{"name":"antigravity","npm":null,"http":{"url":"`+updaterHost+`",`+
		`"download_template":null,"jq_schema":{"format":"json","version":".version","download_url":".url",`+
		`"sha512":{"selector":".sha512","encoding":"hex"}},`+
		`"extract":{"type":"targz","rel_bin":"antigravity"}}}`, body)

	// no embedded cli uses a download template, so construct one
	httpCli := CLI{PkgInfo: pkginfo.PkgInfo{Name: "mycli", HTTP: &pkginfo.HTTP{
		URL: "https://mycli.dev/stable",
		DownloadTemplate: &pkginfo.DownloadTemplate{
			X64URL:   "https://mycli.dev/mycli-$version-linux-x86_64",
			Arm64URL: "https://mycli.dev/mycli-$version-linux-aarch64",
		},
	}}}
	body, err = httpCli.PkgInfoJSON()
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"mycli","npm":null,"http":{"url":"https://mycli.dev/stable",`+
		`"download_template":{"x64_url":"https://mycli.dev/mycli-$version-linux-x86_64",`+
		`"arm64_url":"https://mycli.dev/mycli-$version-linux-aarch64"},"jq_schema":null,"extract":null}}`, body)
}

func TestEnv(t *testing.T) {
	// toggles disable update checks / nonessential traffic. pkg/dmap merges these into every run.
	assert.Equal(t, map[string]string{"PI_SKIP_VERSION_CHECK": "1"}, MustFor("pi").Setup.Env)

	assert.Equal(t, map[string]string{
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
		"DISABLE_AUTOUPDATER":                      "1",
	}, MustFor("claude").Setup.Env)

	assert.Equal(t, map[string]string{"OPENCODE_DISABLE_AUTOUPDATE": "1"}, MustFor("opencode").Setup.Env)

	assert.Empty(t, MustFor("codex").Setup.Env)
	assert.Empty(t, MustFor("antigravity").Setup.Env)
	assert.Equal(t, ".gemini", MustFor("antigravity").ConfigDir)
}

func TestCLI_CLIDataBinds(t *testing.T) {
	authJSON := "{}"
	assert.Equal(t,
		map[string]*string{".local/share/opencode/auth.json": &authJSON},
		MustFor("opencode").Setup.DataBinds)

	for _, name := range []string{"antigravity", "claude", "codex", "pi"} {
		assert.Emptyf(t, MustFor(name).Setup.DataBinds, "%s has no data binds", name)
	}
}

func TestAllowDomains_Valid(t *testing.T) {
	for _, c := range All() {
		for _, d := range c.Setup.Proxied.AllowDomains {
			assert.Nilf(t, firm.Value[string](firmrule.DomainOrAlias(provider.Set().Aliases)).Validate(d).ToNil(), "%s: %s", c.Name, d)
		}
	}
}
