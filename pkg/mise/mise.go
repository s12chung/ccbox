// Package mise manages the devbox's mise config from the host
package mise

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/kit/misekit"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/mfs"
	"github.com/s12chung/ccbox/pkg/util/osutil"
	"github.com/s12chung/ccbox/pkg/util/slug"
)

const (
	// ConfigName is the mise config's name — the project's at the project root,
	// the user's at userdir.Dir()
	ConfigName = "mise.toml"
	// LockExt is a committed lockfile's ext — mise's own is mise.lock
	LockExt = ".lock"
)

// ProjectConfigPath is dir's mise config path
func ProjectConfigPath(projectDir string) string { return filepath.Join(projectDir, ConfigName) }

// UserConfigPath is the user-level mise config's path, seeded by SeedConfig
func UserConfigPath() string { return filepath.Join(userdir.Dir(), ConfigName) }

// LockPath is the config's committed lockfile path, beside it
func LockPath(configPath string) string {
	return strings.TrimSuffix(configPath, filepath.Ext(configPath)) + LockExt
}

// SidecarsPath is the config's dependency sidecars' dir — mise's sidecar root for a
// lockfile beside the config.
func SidecarsPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), ".mise", "locks")
}

// PickedConfigPath is the config the build picks — the project config over the
// user's; "" when neither is present
func PickedConfigPath(projectDir string) string {
	return osutil.PickLayer(ProjectConfigPath(projectDir), UserConfigPath())
}

// TargetConfigPath is the config `mise update`/`lock` target — the picked
// one, or the user's on a user ask
func TargetConfigPath(projectDir string, userAsk bool) (string, error) {
	if userAsk {
		path := UserConfigPath()
		if !osutil.Present(path) {
			return "", fmt.Errorf("mise: no user config at %s", path)
		}
		return path, nil
	}
	path := PickedConfigPath(projectDir)
	if path == "" {
		return "", fmt.Errorf("mise: no mise config to update or lock — expected a project config at %s or the user config at %s",
			ProjectConfigPath(projectDir), UserConfigPath())
	}
	return path, nil
}

// ToolState is a config's [tools] and [bootstrap.packages] state
type ToolState struct {
	Pins         map[string]string
	PostInstalls map[string]string
	// Packages are the config's [bootstrap.packages] keys — bare names
	// (build-essential), sorted
	Packages []string
	// VersionFunc fetches a name's latest version
	VersionFunc func(ctx context.Context, name string) (string, error)
}

// PinFor is the name's pin — written pins as-is, the rest fetched; an
// unresolved pin errors, never renders empty
func (s ToolState) PinFor(ctx context.Context, name string) (string, error) {
	if pin := s.Pins[name]; pin != "" {
		return pin, nil
	}
	if s.VersionFunc != nil {
		pin, err := s.VersionFunc(ctx, name)
		if err != nil {
			return "", err
		}
		if pin != "" {
			return pin, nil
		}
	}
	return "", fmt.Errorf("mise: %s: no pin resolved", name)
}

// SeedToolState is a fresh seed's ToolState: the dev tools as the checks'
// prefill, unpinned — PinFor fetches their versions fresh
func SeedToolState() ToolState {
	pins := make(map[string]string, len(devTools))
	for _, tool := range devTools {
		pins[tool.Name] = ""
	}
	return ToolState{Pins: pins}
}

// toolsFile is the config's tables ToolState reads — the [tools] state
// and the [bootstrap.packages]
type toolsFile struct {
	Tools     map[string]any `toml:"tools"`
	Bootstrap struct {
		Packages map[string]any `toml:"packages"`
	} `toml:"bootstrap"`
}

// ReadToolState reads configPath's [tools] state — the runtime selection's
// source of truth
func ReadToolState(configPath string) (ToolState, error) {
	body, err := os.ReadFile(configPath) // #nosec G304 -- the config's own path
	if err != nil {
		return ToolState{}, err
	}
	var file toolsFile
	if err := toml.Unmarshal(body, &file); err != nil {
		return ToolState{}, fmt.Errorf("mise: %s: %w", configPath, err)
	}
	state := ToolState{
		Pins:         make(map[string]string, len(file.Tools)),
		PostInstalls: make(map[string]string),
	}
	for name, entry := range file.Tools {
		switch entry := entry.(type) {
		case string:
			state.Pins[name] = entry
		case map[string]any: // the postinstall inline table
			state.Pins[name], _ = entry["version"].(string)
			if post, ok := entry["postinstall"].(string); ok {
				state.PostInstalls[name] = post
			}
		}
	}
	pkgs := make([]string, 0, len(file.Bootstrap.Packages))
	for name := range file.Bootstrap.Packages {
		pkg, _ := strings.CutPrefix(name, aptPrefix) // bare names — the manager prefix is the render's to write
		pkgs = append(pkgs, pkg)
	}
	state.Packages = pkgs
	slices.Sort(state.Packages)
	return state, nil
}

// LatestRelease resolves mise's latest installable release — its version is the
// ghcr image's tag
func LatestRelease(ctx context.Context) (string, error) {
	return misekit.Latest(ctx, misekit.IndexSource(aquaIndex{}, nil), "jdx/mise")
}

// LockOptions configures the mise lock run
type LockOptions struct {
	Bump      bool // re-resolve the config's locked versions
	DryRun    bool // preview the resolution — nothing is written
	SkipFresh bool // leave a fresh lock untouched — a missing config is a no-op
}

// Lock runs mise lock for the config through the pure-mise image — lock, sidecars
// and config-hash rewritten, so a bump lands on an unchanged config.
func Lock(ctx context.Context, imageRef, configPath string, o LockOptions) error {
	expander := osutil.Expander{
		Source: configPath, Expansion: LockPath(configPath),
		SHAPath: filepath.Join(userdir.Tmp(), "misesha", slug.Path(configPath)+".sha256"),
	}
	if o.SkipFresh {
		if !osutil.Present(configPath) {
			return nil
		}
		isStale, err := expander.IsStale()
		if err != nil {
			return err
		}
		if !isStale {
			return nil
		}
	}

	ctxD, err := dock.NewCtxD(ctx)
	if err != nil {
		return err
	}
	var args []string
	if o.Bump {
		args = append(args, "--bump")
	}
	//nolint:contextcheck // the chain's context.Background cleanups are deliberate: a cancelled ctx can't block cleanup
	lock, err := docker.GenerateMiseLock(ctxD, docker.MiseLockOptions{
		Image:      imageRef,
		ConfigPath: configPath,
		Args:       args,
		DryRun:     o.DryRun,
	})
	if err != nil {
		return err
	}
	if o.DryRun {
		return nil
	}

	// write the lockfile to disk
	if err := expander.Expand(lock.Lock); err != nil {
		return err
	}
	return replaceSidecars(configPath, lock.Sidecars)
}

// replaceSidecars rewrites the config's sidecars with the generation's. mise prunes
// moved sidecars only at its own save, so clearing first drops any version dir the
// regeneration left behind.
func replaceSidecars(configPath string, sidecars map[string][]byte) error {
	sidecarsPath := SidecarsPath(configPath)
	if err := os.RemoveAll(sidecarsPath); err != nil {
		return err
	}
	for _, rel := range slices.Sorted(maps.Keys(sidecars)) {
		if err := osutil.SafeWriteFile(filepath.Join(sidecarsPath, rel), sidecars[rel]); err != nil {
			return err
		}
	}
	return nil
}

// The mise config lands in the build context at the image's system config, where the
// Dockerfile COPYs docker/mise/: the lock beside the config, the sidecars under
// .mise/locks — mise resolves installs from there.
const (
	contextConfigPath   = "docker/mise/config.toml"
	contextLockPath     = "docker/mise/mise.lock"
	contextSidecarsPath = "docker/mise/.mise/locks"
)

// devTools is the dev-workflow CLIs every devbox gets — rendered after the
// runtimes, ahead of the independent tools
var devTools = []Tool{
	{Name: "ripgrep"},
	{Name: "shellcheck", Hint: "shell linter"},
	{Name: "jq"},
	{Name: "yq", Hint: "jq for YAML"},
}

// DevTools is the dev-workflow CLIs in every config, in render order
func DevTools() []Tool { return slices.Clone(devTools) }

// independentTools is the image's tools independent of the runtime selection —
// the rendered region's tail
var independentTools = []Tool{
	{Name: "aqua:quarylabs/sqruff", Hint: "SQL linter"},
	{Name: "hadolint", Hint: "Dockerfile linter"},
	{Name: "bats", Hint: "bash tests"},
	{
		Name:               "npm:playwright",
		PostInstallCmdTmpl: "playwright install-deps chromium && playwright install chromium",
		PostInstallAlways:  true,
		Comment:            "# --vnc flag uses this chromium as a browser",
		Hint:               "with chrome",
	},
}

// IndependentTools is the image's independent tools, in render order
func IndependentTools() []Tool { return slices.Clone(independentTools) }

// ToolGroup is the packages collapsing into one picker row — the Tool names
// and hints it, the pick answers as the whole group
type ToolGroup struct {
	Tool // the collapsed picker row

	Packages []string
}

// aptTools is the C/C++ toolchain's packages as one group — the pick lands in
// [bootstrap.packages]
var aptTools = ToolGroup{
	Tool:     Tool{Name: "build-essential", Hint: "C/C++"},
	Packages: []string{"build-essential", "pkg-config"},
}

// AptTools is the apt group
func AptTools() ToolGroup {
	return ToolGroup{Tool: aptTools.Tool, Packages: slices.Clone(aptTools.Packages)}
}

// BuildFS is the build fs for the image's `mise install`: the embed with the
// mise config injected where the Dockerfile COPYs it.
func BuildFS(embed fs.FS, projectDir string) (fs.FS, error) {
	configPath := PickedConfigPath(projectDir)
	if configPath == "" {
		return nil, fmt.Errorf("mise: no mise config to build from — expected a project config at %s or the user config at %s",
			ProjectConfigPath(projectDir), UserConfigPath())
	}
	hostConfigFS, err := configFS(configPath)
	if err != nil {
		return nil, err
	}

	merged, err := mfs.NewFS(embed)
	if err != nil {
		return nil, err
	}
	if err := merged.Merge(hostConfigFS); err != nil {
		return nil, err
	}
	return merged, nil
}

// configFS reads the config, its committed lock and its dependency sidecars into the
// build context's files
func configFS(configPath string) (mfs.MapFS, error) {
	config, err := os.ReadFile(configPath) // #nosec G304 -- the config's own path
	if err != nil {
		return nil, err
	}
	lock, err := os.ReadFile(LockPath(configPath)) // #nosec G304 -- the config's own lock path
	if err != nil {
		return nil, err
	}
	context := mfs.MapFS{
		contextConfigPath: {Data: config},
		contextLockPath:   {Data: lock},
	}
	sidecars, err := sidecarsMap(configPath)
	if err != nil {
		return nil, err
	}
	for rel, body := range sidecars {
		context[contextSidecarsPath+"/"+rel] = &mfs.MapFile{Data: body}
	}
	return context, nil
}

// sidecarsMap reads the config's committed sidecar files, keyed by their paths under
// the sidecar root — the generation's own keying. A config without sidecar-backed
// tools reads none.
func sidecarsMap(configPath string) (map[string][]byte, error) {
	files := map[string][]byte{}
	sidecarsPath := SidecarsPath(configPath)
	if osutil.Missing(sidecarsPath) {
		return files, nil
	}
	sidecarsFS := os.DirFS(sidecarsPath)
	err := fs.WalkDir(sidecarsFS, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(sidecarsFS, rel)
		if err != nil {
			return err
		}
		files[rel] = body
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}
