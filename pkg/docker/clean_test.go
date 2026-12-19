package docker

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVolumeCleanOptions_Filters(t *testing.T) {
	vol := NewVolume("cache", "/cache")
	for _, tc := range []struct {
		name                   string
		opts                   VolumeCleanOptions
		project, other, global bool
	}{
		{"project", VolumeCleanOptions{}, true, false, false},
		{"global", VolumeCleanOptions{Global: true}, false, false, true},
		{"all", VolumeCleanOptions{All: true}, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.opts.ProjectDir = "/project"

			args := tc.opts.filters()
			assert.Equal(t, tc.project, args.MatchKVList("label", vol.labels("/project")))
			assert.Equal(t, tc.other, args.MatchKVList("label", vol.labels("/other")))
			assert.Equal(t, tc.global, args.MatchKVList("label", vol.Global().labels("/project")))
			// filter will not match non-ccbox volumes
			assert.False(t, args.MatchKVList("label", map[string]string{"ccbox.project": "/project", "ccbox.global": "true"}))
		})
	}
}
