package docker

import (
	"testing"

	"github.com/docker/docker/api/types/image"
	"github.com/stretchr/testify/assert"
)

func TestImageOptions_StatusForResource(t *testing.T) {
	tests := []struct {
		name       string
		projectDir string
		tags       []string
		inUse      bool
		want       string
	}{
		{"Dangling", "/repo", nil, false, ""},
		{"Global", "", []string{ImageFor("", false)}, false, ""},
		{"ProjectVNC", "/repo", []string{ImageFor("/repo", true)}, false, ""},
		{"InUse", "/repo", nil, true, "in use"},
		{"WrongProject", "/repo", []string{ImageFor("/other", false)}, false, "unrelated tag"},
		{"ExtraTag", "", []string{ImageFor("", true), "other:vnc"}, false, "unrelated tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img := image.Summary{ID: "abc", Labels: defaultLabels(tt.projectDir), RepoTags: tt.tags}
			assert.Equal(t, ImageStatus{ID: img.ID, Tags: tt.tags, SkipReason: tt.want},
				ImageOptions{}.statusForResource(img, map[string]bool{img.ID: tt.inUse}))
		})
	}
}
