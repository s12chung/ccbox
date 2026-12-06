package pkginfo

import (
	"testing"

	"github.com/s12chung/firm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPkgInfo_Validate(t *testing.T) {
	tests := []struct {
		name string
		p    PkgInfo
		want []string
	}{
		{"no install source", PkgInfo{Name: "claude"}, []string{"OneNotNil"}},
		{
			"both install sources",
			PkgInfo{
				Name: "claude",
				Npm:  &Npm{Package: "a"},
				HTTP: &HTTP{URL: "https://x", DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"}},
			},
			[]string{"OneNotNil"},
		},
		{"path escape name", PkgInfo{Name: "../evil", Npm: &Npm{Package: "a"}}, []string{"Name.Match"}},
		{"empty name", PkgInfo{Npm: &Npm{Package: "a"}}, []string{"Name.Match"}},
		{"bad npm", PkgInfo{Name: "claude", Npm: &Npm{Package: "My CLI"}}, []string{"Package.Match"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errMap := firm.ValidateAny(tt.p)
			require.NotEmpty(t, errMap)
			for _, want := range tt.want {
				assert.Contains(t, errMap.Error(), want)
			}
		})
	}
}

func TestNpm_Validate(t *testing.T) {
	tests := []struct {
		name string
		pkg  string
		want []string
	}{
		{"scoped", "@anthropic-ai/claude-code", nil},
		{"plain", "opencode-ai", nil},
		{"empty", "", []string{"Package.Match"}},
		{"uppercase", "MyCLI", []string{"Package.Match"}},
		{"unscoped slash", "foo/bar", []string{"Package.Match"}},
		{"scope without name", "@scope", []string{"Package.Match"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errMap := firm.ValidateAny(Npm{Package: tt.pkg})
			if tt.want == nil {
				assert.Nil(t, errMap.ToNil())
				return
			}
			require.NotEmpty(t, errMap)
			for _, want := range tt.want {
				assert.Contains(t, errMap.Error(), want)
			}
		})
	}
}

func TestPkgInfoFromJSON(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		p, err := FromJSON(`{"name":"claude","npm":{"package":"@anthropic-ai/claude-code"}}`)
		require.NoError(t, err)
		assert.Equal(t, PkgInfo{Name: "claude", Npm: &Npm{Package: "@anthropic-ai/claude-code"}}, p)
	})

	tests := []struct {
		name string
		body string
		want string
	}{
		{"unknown field", `{"name":"x","npm":{"package":"a"},"extra":1}`, "unknown field"},
		{"bad json", `{`, "parse"},
		{"no install source", `{"name":"x"}`, "OneNotNil"},
		{"path escape name", `{"name":"../x","npm":{"package":"a"}}`, "Name.Match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := FromJSON(tt.body)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestIsPinned(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    bool
	}{
		{"exact", "0.9.2", true},
		{"prerelease", "2.0.0-beta.1", true},
		{"build metadata", "2.0.0+build.1", true},
		{"prerelease with build metadata", "2.0.0-beta.1+build.1", true},
		{"latest", "latest", false},
		{"unset", "", false},
		{"range", "^1.0", false},
		{"dist-tag", "next", false},
		{"path traversal", "1.2.3-../../escape", false},
		{"path separator", "1.2.3-beta/escape", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, IsPinned(tt.version))
		})
	}
}

func TestFromJSON_BadFormat(t *testing.T) {
	body := `{"name":"z","http":{"url":"https://z",` +
		`"jq_schema":{"format":"xml","version":".version","download_url":".url"}}}`
	_, err := FromJSON(body)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Format.OneOf")
}

func TestFromJSON_BadSelector(t *testing.T) {
	body := `{"name":"z","http":{"url":"https://z",` +
		`"jq_schema":{"format":"yaml","version":".version]","download_url":".url"}}}`
	_, err := FromJSON(body)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Version.JQExpr")
}
