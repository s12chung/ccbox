package docker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestImageFor(t *testing.T) {
	assert.Equal(t, imageTag, ImageFor("", false))
	assert.Equal(t, imageTag+"-vnc", ImageFor("", true))
	assert.Equal(t, imageTag+"-work-my--repo-uakoE", ImageFor("/work/my-repo", false))
	assert.Equal(t, imageTag+"-work-my--repo-uakoE-vnc", ImageFor("/work/my-repo", true))
}

func TestImageFor_TagLimit(t *testing.T) {
	for _, tt := range []struct {
		name, suffix string
		serveVNC     bool
	}{
		{"Headless", "", false},
		{"VNC", "-vnc", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := "/" + strings.Repeat("a", 128-len("latest--12345")-len(tt.suffix))
			assert.Regexp(t, "^"+imageTag+"-"+path[1:]+"-[A-Za-z0-9_-]{5}"+tt.suffix+"$", ImageFor(path, tt.serveVNC))

			ref := ImageFor(path+"b", tt.serveVNC)
			assert.Len(t, strings.TrimPrefix(ref, "s12chung/ccbox:"), 128)
			assert.Regexp(t, `^s12chung/ccbox:latest-a+--a+b-[A-Za-z0-9_-]{5}`+tt.suffix+`$`, ref)
		})
	}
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
