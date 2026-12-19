package docker

import (
	"errors"
	"slices"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/volume"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

// VolumeStatus describes a ccbox volume's disk usage.
type VolumeStatus struct {
	Name string
	Size int64 // bytes, or -1 when Docker can't measure the volume
}

// VolumeStatuses lists ccbox volumes in the selected scope in name order.
func VolumeStatuses(ctxD *dock.CtxD, opts VolumeOptions) ([]VolumeStatus, error) {
	resp, err := ctxD.D.VolumeList(ctxD.Ctx, volume.ListOptions{Filters: opts.filters()})
	if err != nil || len(resp.Volumes) == 0 {
		return nil, err
	}
	sizes, err := dock.VolumeSizes(ctxD, resp.Volumes)
	if err != nil {
		return nil, err
	}
	statuses := make([]VolumeStatus, 0, len(resp.Volumes))
	for _, vol := range resp.Volumes {
		statuses = append(statuses, VolumeStatus{Name: vol.Name, Size: sizes[vol.Name]})
	}
	slices.SortFunc(statuses, func(a, b VolumeStatus) int { return strings.Compare(a.Name, b.Name) })
	return statuses, nil
}

// VolumeClean returns the volumes it deleted, even on partial failure.
func VolumeClean(ctxD *dock.CtxD, opts VolumeOptions) ([]VolumeStatus, error) {
	statuses, err := VolumeStatuses(ctxD, opts)
	if err != nil {
		return nil, err
	}

	var deleted []VolumeStatus
	var cleanErr error
	for _, s := range statuses {
		err := ctxD.D.VolumeRemove(ctxD.Ctx, s.Name, false)
		switch {
		case err == nil:
			deleted = append(deleted, s)
		case !errdefs.IsNotFound(err):
			cleanErr = errors.Join(cleanErr, err)
		}
	}
	return deleted, cleanErr
}

// VolumeOptions defaults to the current project's cache and mask volumes.
type VolumeOptions struct {
	ProjectDir string
	Global     bool
	All        bool
}

func (opts VolumeOptions) filters() filters.Args {
	args := filters.NewArgs(filters.Arg("label", ccboxLabelKey+"="+trueVolValue))
	switch {
	case opts.Global:
		args.Add("label", ccboxGlobalLabelKey+"="+trueVolValue)
	case !opts.All:
		args.Add("label", ccboxProjectLabelKey+"="+opts.ProjectDir)
	}
	return args
}
