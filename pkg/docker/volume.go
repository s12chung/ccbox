package docker

import (
	"github.com/docker/docker/api/types/volume"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

// VolumeStatus describes a ccbox volume's disk usage.
type VolumeStatus struct {
	Name string
	Size int64 // bytes, or -1 when Docker can't measure the volume
}

func (s VolumeStatus) id() string { return s.Name }

// VolumeStatuses lists ccbox volumes in the selected scope in name order.
func VolumeStatuses(ctxD *dock.CtxD, opts VolumeOptions) ([]VolumeStatus, error) {
	return listStatuses(ctxD, opts)
}

func (opts VolumeOptions) list(ctxD *dock.CtxD) ([]*volume.Volume, error) {
	resp, err := ctxD.D.VolumeList(ctxD.Ctx, volume.ListOptions{Filters: labelFilters(opts.ProjectDir, opts.Global, opts.All)})
	return resp.Volumes, err
}

func (VolumeOptions) allDetails(ctxD *dock.CtxD, vols []*volume.Volume) (map[string]int64, error) {
	return dock.VolumeSizes(ctxD, vols)
}

func (VolumeOptions) statusForResource(vol *volume.Volume, sizes map[string]int64) VolumeStatus {
	return VolumeStatus{Name: vol.Name, Size: sizes[vol.Name]}
}

// VolumeClean returns the volumes it deleted, even on partial failure.
func VolumeClean(ctxD *dock.CtxD, opts VolumeOptions) ([]VolumeStatus, error) {
	return clean(ctxD, opts)
}

func (VolumeStatus) canRemove() bool { return true }
func (s VolumeStatus) remove(ctxD *dock.CtxD) error {
	return ctxD.D.VolumeRemove(ctxD.Ctx, s.Name, false)
}

// VolumeOptions defaults to the current project's cache and mask volumes.
type VolumeOptions struct {
	ProjectDir string
	Global     bool
	All        bool
}
