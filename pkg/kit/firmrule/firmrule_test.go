package firmrule

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/s12chung/firm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRules(t *testing.T) {
	tests := []struct {
		name    string
		rule    firm.Rule
		valid   []string
		invalid []string
	}{
		{
			"Domain", Domain,
			[]string{"x.ai", "githubusercontent.com", "api.anthropic.com"},
			// QuoteMeta can't escape these: a newline would split the rendered ERE line,
			// leaving the egress wall open — a bare TLD opens the whole TLD
			[]string{
				"", "https://x.dev", "X.AI", "x..ai", "x.ai/", "*.x.ai", "com", "localhost", "ccbox-defaults",
				"foo.com\n", "foo.com\r", "foo.com ", "foo\nbar.com",
			},
		},
		{
			"EnvVar", EnvVar,
			[]string{"CLAUDE_CONFIG_DIR", "_FOO", "A"},
			[]string{"", "1FOO", "bad-key", "FOO BAR"},
		},
		{
			"MaskPath", MaskPath,
			[]string{"node_modules", ".idea", "vendor/bundle", "a", "a/.venv", ".local/share/opencode/auth.json"},
			[]string{"", "/etc", "../escape", "..", "./x", ".", "a/..", "a//b", "a/", "x/..", "~/x", "a/~"},
		},
		{
			"MaskGlob", MaskGlob,
			[]string{"secrets", ".ccbox.yaml", ".env.*", "*.pem", "**/*.pem", "dist/**", "**", "*", "a/b/c.txt", "a/.hidden"},
			[]string{"", "/etc", "../escape", "..", "dist/../x", "a/..", "./x", "a/", "//x", "x//y"},
		},
		{
			"HomePath", HomePath,
			[]string{".claude", ".config/opencode", "cli"},
			[]string{"", "/etc/cli", "/"},
		},
		{
			"ContainerPath", ContainerPath,
			[]string{"/usr/local/bin", "/home/ccbox/.npm-global/bin", "/a/b.c", "/a."},
			[]string{"", "/", "/..", "/../etc", "/.", "/a//b", "/a/", "/a/..", "rel/path", "~/x"},
		},
		{
			"Name", Name,
			[]string{"node", "a1", "1x", "a-b-c"},
			[]string{"", "Node", "-a", "a_b", "a.b"},
		},
		{
			"URI", URI,
			[]string{
				"https://example.org/a%20b?q=x&y=2#frag", "mailto:a@example.org", "urn:isbn:9780140328721",
				"my.app+test-1:open this", "http://user@host:bad/%zz", "file:///tmp/a", "FiLe:relative",
			},
			[]string{
				"", "/tmp/a", "./a", "//example.org", "--help", "1app:open", "bad_scheme:open",
				"app:a\x00", "app:a\u0085", "http://host\napp:open",
			},
		},
		{
			"NonFileURI", NonFileURI,
			[]string{"https://example.org", "filemanager:open"},
			[]string{"/tmp/a", "file:///tmp/a", "FILE:/tmp/a", "FiLe:relative"},
		},
		{
			"HTTPSURL", HTTPSURL,
			[]string{"https://x.ai/cli/stable", "https://x.ai/cli/grok-$version-linux-x86_64"},
			[]string{"", "http://x", "ftp://x", "https://", "x.ai/cli"},
		},
		{
			"BindPath", BindPath,
			[]string{"~/shared/fonts", "/srv/ca", "~/.config/git", "~/fonts", "/dot", "/srv"},
			[]string{"", "fonts", "../escape", "fonts/", "enabled", "mnt", "/mnt/../x"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := firm.Value[string](tt.rule)
			for _, s := range tt.valid {
				assert.Nilf(t, v.Validate(s).ToNil(), "want %q valid", s)
			}
			for _, s := range tt.invalid {
				assert.NotEmptyf(t, v.Validate(s), "want %q invalid", s)
			}
		})
	}
}

func TestDomainOrAlias(t *testing.T) {
	aliases := []string{"ccbox-anthropic-provider", "ccbox-all-providers", "ccbox-defaults"}
	v := firm.Value[string](DomainOrAlias(func() []string { return aliases }))
	quoted := make([]string, len(aliases))
	for i, a := range aliases {
		quoted[i] = strconv.Quote(a)
	}

	t.Run("domains and aliases are valid", func(t *testing.T) {
		for _, s := range slices.Concat([]string{"x.ai", "api.anthropic.com"}, aliases) {
			assert.Nilf(t, v.Validate(s).ToNil(), "want %q valid", s)
		}
	})
	t.Run("other values fail with the allowed list", func(t *testing.T) {
		for _, s := range []string{"", "https://x.dev", "X.AI", "ccbox-bogus-provider", "ccbox-set-harness", "ccbox-bogus.dev"} {
			errMap := v.Validate(s)
			require.NotEmptyf(t, errMap, "want %q invalid", s)
			assert.Containsf(t, errMap.Error(), "DomainOrAlias: value is not a domain or one of "+fmt.Sprintf("%v", quoted), s)
		}
	})
	t.Run("type checks to a string", func(t *testing.T) {
		assert.Nil(t, DomainOrAlias(func() []string { return aliases }).TypeCheck(reflect.TypeFor[string]()))
		assert.NotNil(t, DomainOrAlias(func() []string { return aliases }).TypeCheck(reflect.TypeFor[int]()))
	})
	t.Run("resolves the alias list at validation time", func(t *testing.T) {
		loaded := slices.Clone(aliases)
		v := firm.Value[string](DomainOrAlias(func() []string { return loaded }))
		assert.NotEmpty(t, v.Validate("ccbox-user-provider"))
		loaded = append(loaded, "ccbox-user-provider")
		assert.Nil(t, v.Validate("ccbox-user-provider").ToNil())
	})
}

func TestPortList(t *testing.T) {
	v := firm.Value[string](PortList{})

	t.Run("valid csv lists, trimmed", func(t *testing.T) {
		for _, s := range []string{"", "3000", "1", "65535", "3000,7200", " 3000 , 7200 "} {
			assert.Nilf(t, v.Validate(s).ToNil(), "want %q valid", s)
		}
	})
	t.Run("out-of-range, non-numeric, and empty entries fail", func(t *testing.T) {
		for _, s := range []string{"0", "65536", "-1", "x", "3000,x", "3000,", ",3000", "3000,,7200"} {
			errMap := v.Validate(s)
			require.NotEmptyf(t, errMap, "want %q invalid", s)
			assert.Containsf(t, errMap.Error(), "PortList", s)
		}
	})
	t.Run("duplicates fail", func(t *testing.T) {
		errMap := v.Validate("3000,7200,3000")
		require.NotEmpty(t, errMap)
		assert.Contains(t, errMap.Error(), `must not repeat ports, got "3000"`)
	})
	t.Run("the full string names the bad entry", func(t *testing.T) {
		assert.Equal(t, `string.PortList: value must be a comma-separated list of ports 1-65535, got "65536"`, v.Validate("3000,65536").Error())
	})
	t.Run("type checks to a string", func(t *testing.T) {
		assert.Nil(t, PortList{}.TypeCheck(reflect.TypeFor[string]()))
		assert.NotNil(t, PortList{}.TypeCheck(reflect.TypeFor[int]()))
	})
}

func TestTemplate(t *testing.T) {
	v := firm.Value[string](Template{})

	t.Run("parseable bodies and the unset tmpl pass", func(t *testing.T) {
		for _, s := range []string{"", "gem install bundler", "{{range .}} {{.Name}}{{end}}"} {
			assert.Nilf(t, v.Validate(s).ToNil(), "want %q valid", s)
		}
	})
	t.Run("an unparseable body names the parse error", func(t *testing.T) {
		errMap := v.Validate("{{bogus")
		require.NotEmpty(t, errMap)
		assert.Contains(t, errMap.Error(), "Template")
		assert.Contains(t, errMap.Error(), `function "bogus" not defined`)
	})
	t.Run("type checks to a string", func(t *testing.T) {
		assert.Nil(t, Template{}.TypeCheck(reflect.TypeFor[string]()))
		assert.NotNil(t, Template{}.TypeCheck(reflect.TypeFor[int]()))
	})
}
