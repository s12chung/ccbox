package docker

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestImageFor(t *testing.T) {
	assert.Equal(t, imageTag, ImageFor("", false))
	assert.Equal(t, imageTag+"-vnc", ImageFor("", true))
	assert.Equal(t, imageTag+"-work-my--repo", ImageFor("/work/my-repo", false))
	assert.Equal(t, imageTag+"-work-my--repo-vnc", ImageFor("/work/my-repo", true))
}

func TestDefaultLabels(t *testing.T) {
	resourceProjectDir := "/work/myproj"
	assert.Equal(t, map[string]string{
		"ccbox":         "true",
		"ccbox.project": resourceProjectDir,
	}, defaultLabels(resourceProjectDir))
	assert.Equal(t, map[string]string{
		"ccbox":        "true",
		"ccbox.global": "true",
	}, defaultLabels(""))
}

func TestLabelFilters(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		global, all                        bool
		wantProject, wantOther, wantGlobal bool
	}{
		{name: "project", wantProject: true},
		{name: "global", global: true, wantGlobal: true},
		{name: "all", all: true, wantProject: true, wantOther: true, wantGlobal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := labelFilters("/project", tc.global, tc.all)
			assert.Equal(t, tc.wantProject, args.MatchKVList("label", defaultLabels("/project")))
			assert.Equal(t, tc.wantOther, args.MatchKVList("label", defaultLabels("/other")))
			assert.Equal(t, tc.wantGlobal, args.MatchKVList("label", defaultLabels("")))
			// filter will not match non-ccbox volumes
			assert.False(t, args.MatchKVList("label", map[string]string{"ccbox.project": "/project", "ccbox.global": "true"}))
		})
	}
}
