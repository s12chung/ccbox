package docker

import (
	"github.com/s12chung/ccbox/pkg/kit/dock"
	"github.com/s12chung/ccbox/pkg/util/mergeempty"
)

// ensureMounts creates each volume mount's named volume, so the run's mounts resolve,
// chowning each fresh volume's root to its owner — mask volumes hold content the run owns.
func ensureMounts(ctxD *dock.CtxD, imageTag, projectDir string, mounts []Mount) error {
	batches := map[dock.Ownership][]dock.OwnedVolume{}
	for _, mount := range mounts {
		if v, ok := mount.(Volume); ok {
			ownership := v.defaultedOwnership()
			batches[ownership] = append(batches[ownership],
				dock.OwnedVolume{Name: v.name, Labels: v.labels(projectDir)})
		}
	}
	for ownership, vols := range batches {
		if err := dock.EnsureOwnedVolumes(ctxD, imageTag, ownership, vols); err != nil {
			return err
		}
	}
	return nil
}

// mountSpecs renders each mount, in slice order, for the HostConfig.
func mountSpecs(mounts []Mount) []string {
	specs := make([]string, 0, len(mounts))
	for _, mount := range mounts {
		specs = append(specs, mount.spec())
	}
	return specs
}

// Mount is a mount into the devbox container
type Mount interface {
	spec() string // renders the mount's spec
}

// Bind bind-mounts a host path at a container path.
type Bind struct {
	host      string
	container string
	readOnly  bool
}

// NewBind bind-mounts host at container.
func NewBind(host, container string) Bind {
	return Bind{host: host, container: container}
}

// ReadOnly mounts the bind read-only.
func (b Bind) ReadOnly() Bind {
	b.readOnly = true
	return b
}

func (b Bind) spec() string {
	if b.readOnly {
		return b.host + ":" + b.container + ":ro"
	}
	return b.host + ":" + b.container
}

// Volume mounts a named volume at a container path — project-scoped unless Global; a fresh
// volume's root is chowned to its owner at ensureMounts.
type Volume struct {
	name      string
	container string
	global    bool
	ownership *dock.Ownership
}

// NewVolume mounts the named volume at container.
func NewVolume(name, container string) Volume {
	return Volume{name: name, container: container}
}

// Global shares the volume across every project.
func (v Volume) Global() Volume {
	v.global = true
	return v
}

// OwnedBy assigns the uid and gid used for a fresh volume's root.
func (v Volume) OwnedBy(uid, gid string) Volume {
	ownership := dock.Ownership{UID: uid, GID: gid}
	v.ownership = &ownership
	return v
}

func (v Volume) defaultedOwnership() dock.Ownership {
	if v.ownership != nil {
		return *v.ownership
	}
	return dock.Ownership{UID: containerUID, GID: containerGID}
}

func (v Volume) spec() string { return v.name + ":" + v.container }

const (
	ccboxLabelKey         = "ccbox"
	ccboxProjectLabelKey  = "ccbox.project"
	ccboxGlobalLabelKey   = "ccbox.global"
	ccboxHasProxyLabelKey = "ccbox.has_proxy"

	trueVolValue = "true"
)

// volumeLabels marks a volume as ccbox's own.
func volumeLabels() map[string]string { return map[string]string{ccboxLabelKey: trueVolValue} }

// labels stamps v's volume with the ccbox mark plus its scope.
func (v Volume) labels(projectDir string) map[string]string {
	scopedLabels := map[string]string{ccboxProjectLabelKey: projectDir}
	if v.global {
		scopedLabels = map[string]string{ccboxGlobalLabelKey: trueVolValue}
	}
	return mergeempty.Map(volumeLabels(), scopedLabels)
}

// containerUID and containerGID are the unprivileged in-container identity
// (Dockerfile: useradd --uid 1000).
const (
	containerUID = "1000"
	containerGID = "1000"
)

// tmpfsOpts makes a masked dir's tmpfs writable+executable by the container user, so masked
// build outputs (e.g. dist/) can be written and run — Docker's default is root-owned noexec.
const tmpfsOpts = "uid=" + containerUID + ",gid=" + containerGID + ",exec"

func tmpfsMap(paths []string) map[string]string {
	tmpfs := make(map[string]string, len(paths))
	for _, p := range paths {
		tmpfs[p] = tmpfsOpts
	}
	return tmpfs
}
