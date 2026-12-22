package slug

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPath(t *testing.T) {
	assert.Equal(t, "-Users-me-app", Path("/Users/me/app"))
	assert.Equal(t, "name", Path("name"))
	assert.Equal(t, "-", Path("/"))
	assert.Equal(t, "-a-b--c", Path("/a/b-c"))
	assert.Equal(t, "a--b", Path("a-b"))
	assert.Equal(t, "a--b-c--d", Path("a-b/c-d"))
	assert.Equal(t, "-my repo-项目:1.0", Path("/my repo/项目:1.0"))
}

func TestPath_Injective(t *testing.T) {
	assert.NotEqual(t, Path("/a/b-c"), Path("/a/b/c"))
}

func TestDocker(t *testing.T) {
	assert.Empty(t, Docker(""))
	assert.NotEqual(t, Docker("/a-/b"), Docker("/a/-b"))
	assert.Equal(t, "-work-my_repo--0jcE", Docker("/work/my_repo"))
	assert.Equal(t, "-work-my_repo-uWWt6", Docker("/work/my repo"))
	assert.Equal(t, "-work-my_repo-PesrJ", Docker("/work/my+repo"))
}

func TestDockerMax(t *testing.T) {
	const path = "/workspace/deeply/nested/myproject"
	tests := []struct {
		name, path string
		maxLen     int
		want       string
	}{
		{"ExactFit", "/a-b", 11, "-a--b-WQu49"},
		{"InvalidCharacters", "/my repo/项目:1.0", 40, "-my_repo-___1.0-Ll7BO"},
		{"SanitizedAndTruncated", "/my repo/项目:1.0", 17, "-my_--__1.0-Ll7BO"},
		{"EvenSplit", path, 20, "-works--roject-k0zfA"},
		{"OddSplitFavorsRight", path, 21, "-works--project-k0zfA"},
		{"ShortLimit", path, 5, "-k0zf"},
		{"ZeroLimit", path, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, DockerMax(tt.path, tt.maxLen))
		})
	}
}
