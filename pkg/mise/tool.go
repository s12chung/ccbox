package mise

import (
	"context"
	"fmt"
	"strings"
	"text/template"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/s12chung/ccbox/pkg/kit/tomlkit"
)

// Tool is one pick of the mise tools picker — manager-prefixed names render
// into [bootstrap.packages], the rest as [tools] rows
type Tool struct {
	// Name is the tool's name — bare for mise's registry, manager-prefixed
	// otherwise (npm:oxlint, pypi:setuptools)
	Name string `yaml:"name"`

	// PostInstallCmdTmpl is the postinstall as a text/template over PostInstallTools
	PostInstallCmdTmpl string `yaml:"postinstall_cmd_tmpl"`
	// PostInstallTools are the tmpl's packages — none picked, no postinstall
	PostInstallTools []Tool `yaml:"postinstall_tools"`
	// PostInstallAlways renders the tmpl with no packages — a static postinstall
	PostInstallAlways bool `yaml:"postinstall_always"`

	// Comment renders above the row when the tool needs a why
	Comment string `yaml:"comment"`
	// Hint is the mise tools picker's gray note after the name
	Hint string `yaml:"hint"`
}

// postInstallCmd is the tool's final postinstall cmd: the config's written one
// as-is, else the tmpl over the tool's packages
func (t Tool) postInstallCmd(ctx context.Context, state ToolState) (string, error) {
	if post := state.PostInstalls[t.Name]; post != "" {
		return post, nil // the written post carries its packages' pins — they never fetch, never render
	}
	if len(t.PostInstallTools) == 0 && !t.PostInstallAlways {
		return "", nil // no packages picked — the plain pin
	}
	pkgs := make([]postInstallPkg, 0, len(t.PostInstallTools))
	for _, pkg := range t.PostInstallTools {
		version, err := state.PinFor(ctx, pkg.Name)
		if err != nil {
			return "", err
		}
		pkgs = append(pkgs, postInstallPkg{Tool: pkg.Name, Version: version})
	}
	tmpl, err := template.New(t.Name).Parse(t.PostInstallCmdTmpl)
	if err != nil {
		return "", fmt.Errorf("mise: %s: postinstall_cmd_tmpl: %w", t.Name, err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, pkgs); err != nil {
		return "", fmt.Errorf("mise: %s: postinstall_cmd_tmpl: %w", t.Name, err)
	}
	return b.String(), nil
}

// ResolvedTool is a Tool fully resolved to its config row's final values —
// the render reads, never calculates
type ResolvedTool struct {
	Name        string
	Pin         string
	PostInstall string // the final postinstall cmd; "" when the tool has none
	Comment     string // renders above the row when the tool needs a why
}

const resolutionTimeout = 10 * time.Minute

// ResolvedTools returns each tool's config row in input order.
func ResolvedTools(ctx context.Context, tools []Tool, state ToolState) ([]ResolvedTool, error) {
	ctx, cancel := context.WithTimeout(ctx, resolutionTimeout)
	defer cancel()

	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(resolutionConcurrency)
	resolved := make([]ResolvedTool, len(tools))
	for i, tool := range tools {
		group.Go(func() error {
			var err error
			resolved[i], err = newResolvedTool(ctx, tool, state)
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return resolved, nil
}

const resolutionConcurrency = 4

// newResolvedTool fully resolves t: the pin, then the postinstall cmd
func newResolvedTool(ctx context.Context, t Tool, state ToolState) (ResolvedTool, error) {
	rt := ResolvedTool{Name: t.Name, Comment: t.Comment}
	var err error
	rt.Pin, err = state.PinFor(ctx, t.Name)
	if err != nil {
		return ResolvedTool{}, err
	}
	if rt.PostInstall, err = t.postInstallCmd(ctx, state); err != nil {
		return ResolvedTool{}, err
	}
	return rt, nil
}

// row renders one [tools] entry
func (t ResolvedTool) row() string {
	var b strings.Builder
	if t.Comment != "" {
		fmt.Fprintln(&b, t.Comment)
	}
	if t.PostInstall == "" {
		fmt.Fprintf(&b, "%s = %q\n", tomlkit.Key(t.Name), t.Pin)
	} else {
		fmt.Fprintf(&b, "%s = { version = %q, postinstall = %q }\n",
			tomlkit.Key(t.Name), t.Pin, t.PostInstall)
	}
	return b.String()
}

// postInstallPkg is one resolved postinstall package
type postInstallPkg struct {
	Tool    string
	Version string
}

// Name is the tool's name sans its backend prefix — pypi:setuptools's setuptools
func (p postInstallPkg) Name() string {
	return p.Tool[strings.LastIndex(p.Tool, ":")+1:]
}
