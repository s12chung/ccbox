package docker

import (
	"errors"
	"slices"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

// ContainerClean force-removes all project variants and returns the names
// it deleted, even on partial failure.
func ContainerClean(ctxD *dock.CtxD, projectDir string) ([]string, error) {
	resp, err := ctxD.D.ContainerList(ctxD.Ctx, container.ListOptions{
		All:     true,
		Filters: filters.NewArgs(filters.Arg("label", ccboxProjectLabelKey+"="+projectDir)),
	})
	if err != nil {
		return nil, err
	}

	var deleted []string
	var cleanErr error
	for _, c := range resp {
		err := ctxD.D.ContainerRemove(ctxD.Ctx, c.ID, container.RemoveOptions{Force: true})
		switch {
		case err == nil:
			name := c.ID
			if len(c.Names) > 0 {
				name = strings.TrimPrefix(c.Names[0], "/")
			}
			deleted = append(deleted, name)
		case !errdefs.IsNotFound(err):
			cleanErr = errors.Join(cleanErr, err)
		}
	}
	slices.Sort(deleted)
	return deleted, cleanErr
}
