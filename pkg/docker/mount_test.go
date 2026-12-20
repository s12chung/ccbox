package docker

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/s12chung/ccbox/pkg/kit/dock"
)

func TestMountSpecs(t *testing.T) {
	assert.Equal(t, []string{
		"/host/a:/a",
		"vol-b:/b:ro",
	}, mountSpecs([]Mount{
		NewBind("/host/a", "/a"),
		NewBind("vol-b", "/b").ReadOnly(),
	}))
	assert.Empty(t, mountSpecs(nil))
}

func TestBind(t *testing.T) {
	assert.Equal(t, "/host/dir:/home/ccbox/dir", NewBind("/host/dir", "/home/ccbox/dir").spec())
	assert.Equal(t, "/host/dir:/home/ccbox/dir:ro", NewBind("/host/dir", "/home/ccbox/dir").ReadOnly().spec())
}

func TestVolume(t *testing.T) {
	volume := NewVolume("ccbox-vol", "/home/ccbox/dir")

	assert.Equal(t, "ccbox-vol:/home/ccbox/dir", volume.spec())
	assert.Equal(t, dock.Ownership{UID: containerUID, GID: containerGID}, volume.defaultedOwnership())
	assert.Equal(t, dock.Ownership{UID: "0", GID: "42"}, volume.OwnedBy("0", "42").defaultedOwnership())
}

func TestTmpfsMap(t *testing.T) {
	got := tmpfsMap([]string{"/home/ccbox/proj/.idea", "/home/ccbox/proj/dist"})

	assert.Equal(t, map[string]string{
		"/home/ccbox/proj/.idea": tmpfsOpts,
		"/home/ccbox/proj/dist":  tmpfsOpts,
	}, got)
	assert.Equal(t, "uid=1000,gid=1000,exec", tmpfsOpts)
}
