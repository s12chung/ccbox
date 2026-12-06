package pkginfo

import (
	"reflect"
	"runtime"
	"testing"

	"github.com/s12chung/firm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHTTP_ArchedURL(t *testing.T) {
	arch := "x64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}

	r := HTTP{URL: "https://x.ai/manifest?platform=linux-$arch"}
	assert.Equal(t, "https://x.ai/manifest?platform=linux-"+arch, r.ArchedURL())

	r.URL = "https://x.ai/manifests/linux_$goarch.json"
	assert.Equal(t, "https://x.ai/manifests/linux_"+runtime.GOARCH+".json", r.ArchedURL())

	r.URL = "https://x.ai/manifests/$arch-$goarch.json"
	assert.Equal(t, "https://x.ai/manifests/"+arch+"-"+runtime.GOARCH+".json", r.ArchedURL())

	r.URL = "https://x.ai/manifest"
	assert.Equal(t, r.URL, r.ArchedURL())
}

func TestHTTP_Validate(t *testing.T) {
	tests := []struct {
		name string
		src  HTTP
		want []string
	}{
		{
			"ok template",
			HTTP{
				URL: "https://x.ai/cli/stable",
				DownloadTemplate: &DownloadTemplate{
					X64URL:   "https://x.ai/cli/grok-$version-linux-x86_64",
					Arm64URL: "https://x.ai/cli/grok-$version-linux-aarch64",
				},
			},
			nil,
		},
		{
			"ok manifest deb",
			HTTP{
				URL: "https://zcode.z.ai/manifest/linux-$arch",
				JQSchema: &JQSchema{
					Format:      "yaml",
					Version:     ".version",
					DownloadURL: `.files[] | select(.url | endswith(".deb")) | .url`,
					Sha512: &Sha512Pin{
						Selector: `.files[] | select(.url | endswith(".deb")) | .sha512`,
						Encoding: "base64",
					},
				},
				Extract: &Extract{Type: "deb", RelBin: "opt/ZCode/zcode"},
			},
			nil,
		},
		{
			"jq with template",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				JQSchema:         &JQSchema{Format: "json", Version: ".path"},
			},
			[]string{"OneNotNil"},
		},
		{
			"sha512 with template",
			HTTP{
				URL:              "https://x.ai/cli/stable",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				JQSchema:         &JQSchema{Format: "yaml", Version: ".version", Sha512: &Sha512Pin{Selector: ".sha512"}},
			},
			[]string{"OneNotNil"},
		},
		{
			"no download source",
			HTTP{
				URL: "https://zcode.z.ai/manifest",
			},
			[]string{"OneNotNil"},
		},
		{
			"template-nil-without-download_url",
			HTTP{
				URL:      "https://zcode.z.ai/manifest",
				JQSchema: &JQSchema{Format: "yaml", Version: ".version"},
			},
			[]string{"DownloadURL.Present"},
		},
		{
			"non-https url",
			HTTP{
				URL:              "http://x.ai/cli/stable",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
			},
			[]string{"URL.Match"},
		},
		{
			"non-https template",
			HTTP{
				URL:              "https://x.ai/cli/stable",
				DownloadTemplate: &DownloadTemplate{X64URL: "ftp://x", Arm64URL: "https://x"},
			},
			[]string{"X64URL.Match"},
		},
		{
			"unknown extract type",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				Extract:          &Extract{Type: "rpm", RelBin: "opt/ZCode/zcode"},
			},
			[]string{"Type.OneOf"},
		},
		{
			"extract without rel_bin",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				Extract:          &Extract{Type: "deb"},
			},
			[]string{"RelBin.RelBinPath"},
		},
		{
			"rel_bin traversal",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				Extract:          &Extract{Type: "deb", RelBin: "../../outside"},
			},
			[]string{"RelBin.RelBinPath"},
		},
		{
			"absolute rel_bin",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				Extract:          &Extract{Type: "deb", RelBin: "/outside"},
			},
			[]string{"RelBin.RelBinPath"},
		},
		{
			"bad jq format",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				JQSchema:         &JQSchema{Format: "xml", Version: ".version"},
			},
			[]string{"Format.OneOf"},
		},
		{
			"empty jq version",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				JQSchema:         &JQSchema{Format: "yaml"},
			},
			[]string{"Version.Present"},
		},
		{
			"bad jq selector",
			HTTP{
				URL:              "https://zcode.z.ai/manifest",
				DownloadTemplate: &DownloadTemplate{X64URL: "https://x", Arm64URL: "https://x"},
				JQSchema:         &JQSchema{Format: "yaml", Version: ".version]"},
			},
			[]string{"Version.JQExpr"},
		},
		{
			"bad download_url selector",
			HTTP{
				URL:      "https://zcode.z.ai/manifest",
				JQSchema: &JQSchema{Format: "yaml", Version: ".version", DownloadURL: ".files["},
			},
			[]string{"DownloadURL.JQExpr"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errMap := firm.ValidateAny(tt.src)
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

func TestJQExpr_TypeCheck(t *testing.T) {
	assert.Nil(t, jqExpr{}.TypeCheck(reflect.TypeFor[string]()))

	for _, typ := range []reflect.Type{reflect.TypeFor[int](), reflect.TypeFor[bool](), reflect.TypeFor[[]string]()} {
		err := jqExpr{}.TypeCheck(typ)
		require.NotNilf(t, err, "want %s rejected", typ)
		assert.Equalf(t, "JQExpr: value is not a String, got "+typ.String(), err.Error(), "%s", typ)
	}
}

func TestJQExpr_ValidateValue(t *testing.T) {
	valid := []string{
		".",
		".version",
		".path.to.version",
		".[0]",
		".[\"a b\"]",
		".version // \"latest\"",
		"$x",
		"", // gojq parses the empty program; emptiness is rule.Present's concern
	}
	invalid := []string{
		".version]",
		"{",
		".version..",
	}
	for _, s := range valid {
		assert.Nilf(t, jqExpr{}.ValidateValue(reflect.ValueOf(s)).ToNil(), "want %q valid", s)
	}
	for _, s := range invalid {
		errMap := jqExpr{}.ValidateValue(reflect.ValueOf(s))
		require.NotEmptyf(t, errMap, "want %q invalid", s)
		assert.Containsf(t, errMap.Error(), "is not a valid jq expression", "%q", s)
	}

	// the rendered message carries the underlying gojq parse error
	errMap := jqExpr{}.ValidateValue(reflect.ValueOf(".version]"))
	assert.Contains(t, errMap.Error(), `unexpected token "]"`)
}
