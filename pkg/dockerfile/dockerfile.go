// Package dockerfile renders the image's Dockerfile from its embedded
// Dockerfile.tmpl. PatchFS layers the render over the build context.
package dockerfile

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"golang.org/x/sync/errgroup"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/kit/hubkit"
	"github.com/s12chung/ccbox/pkg/mise"
	"github.com/s12chung/ccbox/pkg/models/runtime"
	"github.com/s12chung/ccbox/pkg/util/mfs"
	"github.com/s12chung/ccbox/pkg/util/slicex"
)

var (
	//go:embed Dockerfile.tmpl
	tmplBody []byte
	tmpl     = template.Must(template.New("Dockerfile.tmpl").Parse(string(tmplBody)))
)

// regions is the tmpl's data; its exported methods and fields are the tmpl's actions.
type regions struct {
	cfg.Images

	runtimes []runtime.Runtime
}

// AptBuildDeps renders the from-source compile RUN's $buildDeps
func (r regions) AptBuildDeps() string {
	return strings.Join(r.collect(func(rt runtime.Runtime) []string { return rt.AptBuildDeps }), " ")
}

// EnvBuildDeps renders the from-source install RUN's env exports — the RUN's
// shell alone; the baked image only sees what EnvVars redefines
func (r regions) EnvBuildDeps() string {
	var b strings.Builder
	for _, rt := range r.runtimes {
		for _, k := range slices.Sorted(maps.Keys(rt.EnvBuildDeps)) {
			fmt.Fprintf(&b, "    export %s=%s; \\\n", k, rt.EnvBuildDeps[k])
		}
	}
	return b.String()
}

// PATHDirs puts system binaries before mise shims and user binaries after them.
func (r regions) PATHDirs(isSystem bool) string {
	dirs := r.collect(func(rt runtime.Runtime) []string { return rt.BinEntries })
	entries := slicex.Filter(dirs, func(dir string) bool {
		return strings.HasPrefix(dir, "/usr/local/") == isSystem
	})
	if len(entries) == 0 {
		return ""
	}
	return ":" + strings.Join(entries, ":")
}

// EnvVars renders the runtimes' image env pairs
func (r regions) EnvVars() string {
	return strings.Join(r.collect(func(rt runtime.Runtime) []string { return dock.SortedEnv(rt.EnvVars) }), " ")
}

// CacheDirs renders the generated mkdir RUN's cache volume mountpoints
func (r regions) CacheDirs() string {
	return strings.Join(r.collect(func(rt runtime.Runtime) []string { return rt.CacheVolumes }), " ")
}

// collect gathers field's items, keeping All()'s order
func (r regions) collect(field func(runtime.Runtime) []string) []string {
	items := make([]string, 0, len(r.runtimes))
	for _, rt := range r.runtimes {
		items = append(items, field(rt)...)
	}
	return items
}

// PatchFS renders the Dockerfile.tmpl and layers it over fsys as the context's
// Dockerfile.
func PatchFS(fsys fs.FS, runtimes []runtime.Runtime, images cfg.Images) (fs.FS, error) {
	body, err := render(runtimes, images)
	if err != nil {
		return nil, err
	}
	merged, err := mfs.NewFS(fsys)
	if err != nil {
		return nil, err
	}
	if err := merged.Merge(mfs.MapFS{"Dockerfile": {Data: body}}); err != nil {
		return nil, err
	}
	return merged, nil
}

func render(runtimes []runtime.Runtime, images cfg.Images) ([]byte, error) {
	var b bytes.Buffer
	if err := tmpl.Execute(&b, regions{runtimes: runtimes, Images: images}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

var (
	// latestMiseRelease is indirected so tests can stub the fetch
	latestMiseRelease = mise.LatestRelease
	// latestBaseTag is indirected so tests can stub the fetch
	latestBaseTag = func(ctx context.Context) (string, error) {
		return hubkit.LatestTag(ctx, "library/debian", regexp.MustCompile(`^trixie-\d{8}-slim$`))
	}
)

// LatestImages resolves the FROM images' latest pins
func LatestImages(ctx context.Context) (cfg.Images, error) {
	group, ctx := errgroup.WithContext(ctx)
	var baseTag, miseVersion string

	group.Go(func() error {
		var err error
		baseTag, err = latestBaseTag(ctx)
		return err
	})
	group.Go(func() error {
		var err error
		miseVersion, err = latestMiseRelease(ctx)
		return err
	})
	if err := group.Wait(); err != nil {
		return cfg.Images{}, err
	}
	return cfg.Images{Base: "debian:" + baseTag, Mise: "ghcr.io/jdx/mise:" + miseVersion}, nil
}
