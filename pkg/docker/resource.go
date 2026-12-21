package docker

import (
	"errors"
	"slices"
	"strings"

	"github.com/containerd/errdefs"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

type resourceLister[R, D any, S resource] interface {
	list(ctxD *dock.CtxD) ([]R, error)
	allDetails(ctxD *dock.CtxD, resources []R) (D, error)
	statusForResource(resource R, allDetails D) S
}

type resource interface {
	id() string
}

func listStatuses[R, D any, S resource](ctxD *dock.CtxD, lister resourceLister[R, D, S]) ([]S, error) {
	resources, err := lister.list(ctxD)
	if err != nil || len(resources) == 0 {
		return nil, err
	}
	allDetails, err := lister.allDetails(ctxD, resources)
	if err != nil {
		return nil, err
	}
	statuses := make([]S, 0, len(resources))
	for _, resource := range resources {
		statuses = append(statuses, lister.statusForResource(resource, allDetails))
	}
	slices.SortFunc(statuses, func(a, b S) int { return strings.Compare(a.id(), b.id()) })
	return statuses, nil
}

type removableResource interface {
	resource
	canRemove() bool
	remove(ctxD *dock.CtxD) error
}

func clean[R, D any, S removableResource](ctxD *dock.CtxD, lister resourceLister[R, D, S]) ([]S, error) {
	statuses, err := listStatuses(ctxD, lister)
	if err != nil {
		return nil, err
	}

	var deleted []S
	var cleanErr error
	for _, s := range statuses {
		if !s.canRemove() {
			continue
		}
		err := s.remove(ctxD)
		switch {
		case err == nil:
			deleted = append(deleted, s)
		case !errdefs.IsNotFound(err):
			cleanErr = errors.Join(cleanErr, err)
		}
	}
	return deleted, cleanErr
}
