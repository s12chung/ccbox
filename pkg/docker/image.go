package docker

import (
	"github.com/docker/docker/api/types/image"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

// ImageStatus describes a ccbox image and what prevents its removal.
type ImageStatus struct {
	ID         string
	Tags       []string
	SkipReason string
}

func (s ImageStatus) id() string { return s.ID }

// ImageStatuses lists ccbox images in the selected scope in ID order.
func ImageStatuses(ctxD *dock.CtxD, opts ImageOptions) ([]ImageStatus, error) {
	return listStatuses(ctxD, opts)
}

func (opts ImageOptions) list(ctxD *dock.CtxD) ([]image.Summary, error) {
	return ctxD.D.ImageList(ctxD.Ctx, image.ListOptions{All: true, Filters: labelFilters(opts.ProjectDir, opts.Global, opts.All)})
}

func (ImageOptions) allDetails(ctxD *dock.CtxD, _ []image.Summary) (map[string]bool, error) {
	return dock.ImagesInUse(ctxD)
}

func (ImageOptions) statusForResource(img image.Summary, inUse map[string]bool) ImageStatus {
	s := ImageStatus{ID: img.ID, Tags: img.RepoTags}
	if inUse[img.ID] {
		s.SkipReason = "in use"
		return s
	}
	// Derived images inherit labels, but not the original tags.
	imageProjectDir := img.Labels[ccboxProjectLabelKey]
	for _, tag := range img.RepoTags {
		if tag != ImageFor(imageProjectDir, false) && tag != ImageFor(imageProjectDir, true) {
			s.SkipReason = "unrelated tag"
			break
		}
	}
	return s
}

// ImageClean returns the images it deleted, even on partial failure.
func ImageClean(ctxD *dock.CtxD, opts ImageOptions) ([]ImageStatus, error) {
	return clean(ctxD, opts)
}

func (s ImageStatus) canRemove() bool { return s.SkipReason == "" }
func (s ImageStatus) remove(ctxD *dock.CtxD) error {
	_, err := ctxD.D.ImageRemove(ctxD.Ctx, s.ID, image.RemoveOptions{Force: false, PruneChildren: false})
	return err
}

// ImageOptions defaults to the current project's images.
type ImageOptions struct {
	ProjectDir string
	Global     bool
	All        bool
}
