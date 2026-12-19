package docker

import (
	"errors"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

// ContainerClean removes the projectDir's devbox containers (every variant), found
// by their label — running ones are stopped, like conflictErr's `docker rm -f` fix
func ContainerClean(ctxD *dock.CtxD, projectDir string) error {
	resp, err := ctxD.D.ContainerList(ctxD.Ctx, container.ListOptions{
		All:     true,
		Filters: filters.NewArgs(filters.Arg("label", ccboxProjectLabelKey+"="+projectDir)),
	})
	if err != nil {
		return err
	}

	var errs []error
	for _, c := range resp {
		if err := ctxD.D.ContainerRemove(ctxD.Ctx, c.ID, container.RemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
