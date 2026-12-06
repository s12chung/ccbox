package pkginfo

import (
	"io/fs"
	"reflect"
	"regexp"
	"runtime"
	"strings"

	"github.com/itchyny/gojq"
	"github.com/s12chung/firm"
	"github.com/s12chung/firm/rule"
)

// HTTP installs the CLI from a https URL.
type HTTP struct {
	// URL is the version endpoint — a bare version when DownloadTemplate is set, a
	// manifest when JQSchema is. $arch and $goarch per ArchedURL
	URL string `json:"url" yaml:"url"`

	// DownloadTemplate and JQSchema are the two modes — exactly one is set, else rejected at load
	DownloadTemplate *DownloadTemplate `json:"download_template" yaml:"download_template"`
	JQSchema         *JQSchema         `json:"jq_schema"         yaml:"jq_schema"`

	// Extract is nil when the downloaded file is the executable
	Extract *Extract `json:"extract" yaml:"extract"`
}

// ArchedURL returns URL with $arch substituted by the running arch's vendor name
// (x64/arm64) and $goarch by its Go name (amd64/arm64); a url without either
// passes through.
func (r HTTP) ArchedURL() string {
	arch, ok := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	if !ok {
		return r.URL
	}
	return strings.NewReplacer("$arch", arch, "$goarch", runtime.GOARCH).Replace(r.URL)
}

// DownloadTemplate carries the per-arch download URL templates.
type DownloadTemplate struct {
	X64URL   string `json:"x64_url"   yaml:"x64_url"`   // a literal $version is substituted at download
	Arm64URL string `json:"arm64_url" yaml:"arm64_url"` // a literal $version is substituted at download
}

// JQSchema queries the manifest's document with jq selectors.
type JQSchema struct {
	Format      string     `json:"format"       yaml:"format"`       // the document's parser
	Version     string     `json:"version"      yaml:"version"`      // resolves the version
	DownloadURL string     `json:"download_url" yaml:"download_url"` // names the file to download
	Sha512      *Sha512Pin `json:"sha512"       yaml:"sha512"`       // verifies the file's hash at download
}

// Sha512Pin is the downloaded file's pinned hash.
type Sha512Pin struct {
	Selector string `json:"selector" yaml:"selector"` // locates it in the document
	Encoding string `json:"encoding" yaml:"encoding"` // base64 (StdEncoding) or hex
}

// Extract is the packaged download's unpacking: Type names the unpacker, RelBin
// is the executable's path inside the extracted tree.
type Extract struct {
	Type   string `json:"type"    yaml:"type"`
	RelBin string `json:"rel_bin" yaml:"rel_bin"`
}

func init() {
	https := rule.Match{Regexp: regexp.MustCompile(`^https://\S+$`)}
	firm.MustRegisterType(firm.NewDefinition[HTTP]().
		ValidatesSelf(rule.OneNotNil{Fields: []string{"DownloadTemplate", "JQSchema"}}).
		Validates(firm.RuleMap{
			"URL":              {https},
			"DownloadTemplate": {firm.Backed()},
			"JQSchema":         {firm.Backed()},
			"Extract":          {firm.Backed()},
		}))
	firm.MustRegisterType(firm.NewDefinition[DownloadTemplate]().Validates(firm.RuleMap{
		"X64URL":   {https},
		"Arm64URL": {https},
	}))
	firm.MustRegisterType(firm.NewDefinition[JQSchema]().Validates(firm.RuleMap{
		"Format":      {rule.OneOf[string]{Values: []string{"yaml", "json"}}},
		"Version":     {jqExpr{}, rule.Present{}},
		"DownloadURL": {jqExpr{}, rule.Present{}},
		"Sha512":      {firm.Backed()},
	}))
	firm.MustRegisterType(firm.NewDefinition[Sha512Pin]().Validates(firm.RuleMap{
		"Selector": {jqExpr{}, rule.Present{}},
		"Encoding": {rule.OneOf[string]{Values: []string{"base64", "hex"}}},
	}))
	firm.MustRegisterType(firm.NewDefinition[Extract]().Validates(firm.RuleMap{
		"Type":   {rule.OneOf[string]{Values: []string{"deb", "targz"}}},
		"RelBin": {relBinPath{}},
	}))
}

const relBinPathName = "RelBinPath"

type relBinPath struct{}

func (relBinPath) TypeCheck(typ reflect.Type) *firm.RuleTypeError {
	if typ.Kind() != reflect.String {
		return firm.NewRuleTypeError(relBinPathName, typ, "is not a String")
	}
	return nil
}

func (relBinPath) ValidateValue(value reflect.Value) firm.ErrorMap {
	if relBin := value.String(); relBin != "." && fs.ValidPath(relBin) {
		return nil
	}
	return firm.ErrorMap{relBinPathName: firm.TemplateError{Template: "must be a relative path without traversal"}}
}

const jqExprName = "JQExpr"

// jqExpr is a jq selector: gojq parses it at validation — host CLI.yaml loads
// reject syntax errors at startup; its semantics stay a runtime check.
type jqExpr struct{}

// TypeCheck restricts the rule to strings.
func (jqExpr) TypeCheck(typ reflect.Type) *firm.RuleTypeError {
	if typ.Kind() != reflect.String {
		return firm.NewRuleTypeError(jqExprName, typ, "is not a String")
	}
	return nil
}

// ValidateValue validates the selector's syntax (assumes TypeCheck is called).
func (jqExpr) ValidateValue(value reflect.Value) firm.ErrorMap {
	if _, err := gojq.Parse(value.String()); err != nil {
		return firm.ErrorMap{jqExprName: firm.TemplateError{
			Template:       "is not a valid jq expression: {{.Err}}",
			TemplateFields: map[string]string{"Err": err.Error()},
		}}
	}
	return nil
}
