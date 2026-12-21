package docker

import (
	"testing"

	"github.com/containerd/errdefs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func TestListStatuses(t *testing.T) {
	a := &stubResource{name: "a"}
	b := &stubResource{name: "b"}
	lister := &stubResourceLister{
		resources: []string{"first", "second"},
		details:   map[string]*stubResource{"first": b, "second": a},
	}

	statuses, err := listStatuses(nil, lister)
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"first", "second"}}, lister.batches)
	assert.Equal(t, []*stubResource{a, b}, statuses)
}

func TestListStatuses_Empty(t *testing.T) {
	lister := &stubResourceLister{}

	statuses, err := listStatuses(nil, lister)
	require.NoError(t, err)
	assert.Empty(t, statuses)
	assert.Empty(t, lister.batches)
}

func TestClean(t *testing.T) {
	free := &stubResource{name: "free"}
	busy := &stubResource{name: "busy", inUse: true}
	gone := &stubResource{name: "gone", removeErr: errdefs.ErrNotFound}
	lister := &stubResourceLister{
		resources: []string{"busy", "gone", "free"},
		details:   map[string]*stubResource{"busy": busy, "gone": gone, "free": free},
	}

	deleted, err := clean(nil, lister)
	require.NoError(t, err)
	assert.Equal(t, []*stubResource{free}, deleted)
	assert.False(t, busy.attempted)
	assert.True(t, free.attempted)
	assert.True(t, gone.attempted)
}

func TestClean_ListErrors(t *testing.T) {
	tests := []struct {
		name       string
		listErr    error
		detailsErr error
	}{
		{"List", assert.AnError, nil},
		{"Details", nil, assert.AnError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &stubResource{name: "a"}
			lister := &stubResourceLister{
				resources:  []string{"a"},
				details:    map[string]*stubResource{"a": r},
				listErr:    tt.listErr,
				detailsErr: tt.detailsErr,
			}

			deleted, err := clean(nil, lister)
			require.ErrorIs(t, err, assert.AnError)
			assert.Empty(t, deleted)
			assert.False(t, r.attempted)
		})
	}
}

func TestClean_PartialFailure(t *testing.T) {
	a := &stubResource{name: "a", removeErr: assert.AnError}
	b := &stubResource{name: "b", removeErr: errdefs.ErrConflict}
	c := &stubResource{name: "c"}
	lister := &stubResourceLister{
		resources: []string{"a", "b", "c"},
		details:   map[string]*stubResource{"a": a, "b": b, "c": c},
	}

	deleted, err := clean(nil, lister)
	// errors are joined
	require.ErrorIs(t, err, assert.AnError)
	require.ErrorIs(t, err, errdefs.ErrConflict)
	assert.Equal(t, []*stubResource{c}, deleted)
	assert.True(t, c.attempted)
}

type stubResourceLister struct {
	resources []string
	details   map[string]*stubResource
	batches   [][]string

	listErr    error
	detailsErr error
}

func (l *stubResourceLister) list(*dock.CtxD) ([]string, error) {
	return l.resources, l.listErr
}

func (l *stubResourceLister) allDetails(_ *dock.CtxD, resources []string) (map[string]*stubResource, error) {
	l.batches = append(l.batches, resources)
	return l.details, l.detailsErr
}

func (*stubResourceLister) statusForResource(resource string, allDetails map[string]*stubResource) *stubResource {
	return allDetails[resource]
}

type stubResource struct {
	name      string
	inUse     bool
	removeErr error
	attempted bool
}

func (s *stubResource) id() string { return s.name }

func (s *stubResource) canRemove() bool { return !s.inUse }

func (s *stubResource) remove(*dock.CtxD) error {
	s.attempted = true
	return s.removeErr
}
