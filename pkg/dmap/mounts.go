package dmap

import (
	"cmp"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/s12chung/ccbox/pkg/cfg"
	"github.com/s12chung/ccbox/pkg/dmap/share"
	"github.com/s12chung/ccbox/pkg/docker"
	"github.com/s12chung/ccbox/pkg/models/cli"
	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/slug"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/install"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/util/klean"
)

// miseDataMount is the user mise data dir's container path, tmpfs-masked so ad-hoc
// `mise use` installs die with the run instead of persisting to shadow the system installs
const miseDataMount = pkginfo.ContainerHome + "/.local/share/mise"

// tmpfsMasks maps each project-relative dir to its masked container path.
func tmpfsMasks(projectDir string, relDirs []string) []string {
	workspace := workspaceMount(projectDir)
	paths := make([]string, 0, len(relDirs))
	for _, d := range relDirs {
		paths = append(paths, filepath.Join(workspace, d))
	}
	return paths
}

// binds composes the run's binds and volumes in a deterministic order
func (rm *RunMap) binds(isProxied bool) ([]docker.Mount, func() error, error) {
	c := rm.cfg.CLI()
	projectDir := rm.cfg.ProjectDir()
	var scratchBind, persistBind klean.ShareBind
	clean, err := klean.Share{
		share.AgentsMd(c.Name, isProxied),
		share.PersistDir(projectDir),
	}.Begin(&scratchBind, &persistBind)
	if err != nil {
		return nil, clean, err
	}

	return slices.Concat(
		[]docker.Mount{
			docker.NewBind(projectDir, workspaceMount(projectDir)),
			docker.NewBind(cli.UserConfigDir(c.Name), path.Join(pkginfo.ContainerHome, c.ConfigDir)),
			docker.NewBind(persistBind.HostPath, persistBind.ContainerPath),
		},
		shareBinds(share.SkillsBind(c.Name)),
		proxyAllowBind(projectDir, rm.cfg.IsVNC(), isProxied),
		volumes(rootOwnedVolumes(rm.cfg.IsVNC()), true, true),
		volumes(cacheVolumeNames(projectDir, rm.cacheVolumes), false, false),
		fileMasks(projectDir, rm.cfg.TmpfsMasksFiles()),
		volumeMasks(projectDir, rm.cfg.VolumeMasksPresent()),
		configFileMask(projectDir),
		readOnlyGlobBinds(projectDir, rm.cfg.ReadOnlyPathsPresent()),
		readOnlyBinds(rm.cfg.ReadOnlyBindsPresent()),
		dataBinds(CLIDataDir(userdir.Dir(), c.Name), c.Setup.DataBindMounts(false)),
		rm.guiAppDataBinds(isProxied),
		shareBinds(scratchBind),
	), clean, nil
}

func proxyAllowBind(projectDir string, serveVNC, isProxied bool) []docker.Mount {
	if !isProxied {
		return nil
	}
	return []docker.Mount{docker.NewBind(proxyLiveDir(projectDir, serveVNC), pkginfo.ProxyMount).ReadOnly()}
}

// volumes renders a name→dir map as volume binds under the given scope, sorted for a
// deterministic spec.
func volumes(nameDirs map[string]string, global, isRootOwned bool) []docker.Mount {
	volumes := make([]docker.Mount, 0, len(nameDirs))
	for _, name := range slices.Sorted(maps.Keys(nameDirs)) {
		volume := docker.NewVolume(name, nameDirs[name])
		if global {
			volume = volume.Global()
		}
		if isRootOwned {
			volume = volume.OwnedBy("0", "0")
		}
		volumes = append(volumes, volume)
	}
	return volumes
}

// fileMasks masks each project-relative file with a read-write /dev/null bind: reads see an
// empty file, writes are discarded — the host file is never touched.
func fileMasks(projectDir string, relFiles []string) []docker.Mount {
	workspace := workspaceMount(projectDir)
	binds := make([]docker.Mount, 0, len(relFiles))
	for _, f := range relFiles {
		binds = append(binds, docker.NewBind("/dev/null", filepath.Join(workspace, f)))
	}
	return binds
}

// volumeMasks masks each load-validated project-relative dir with a persistent
// per-project volume; ensured fresh, then chowned to the container user, so the run's
// own content seeds it.
func volumeMasks(projectDir string, relDirs []string) []docker.Mount {
	volumes := make([]docker.Mount, 0, len(relDirs))
	for _, d := range relDirs {
		volumes = append(volumes, docker.NewVolume(volumeName(projectDir, d), filepath.Join(workspaceMount(projectDir), d)))
	}
	return volumes
}

// configFileMask masks an absent project config
func configFileMask(projectDir string) []docker.Mount {
	configPath := cfg.ProjectConfigFile(projectDir)

	var mounts []docker.Mount
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		mounts = []docker.Mount{docker.NewBind("/dev/null", filepath.Join(workspaceMount(projectDir), filepath.Base(configPath)))}
	}
	return mounts
}

// readOnlyGlobBinds re-mounts each walk-matched project-relative path read-only.
func readOnlyGlobBinds(projectDir string, relPaths []string) []docker.Mount {
	workspace := workspaceMount(projectDir)
	binds := make([]docker.Mount, 0, len(relPaths))
	for _, p := range relPaths {
		binds = append(binds, docker.NewBind(filepath.Join(projectDir, p), filepath.Join(workspace, p)).ReadOnly())
	}
	return binds
}

// readOnlyBinds binds each host path read-only at its container mount, sorted by the mount for
// a deterministic spec.
func readOnlyBinds(binds map[string]string) []docker.Mount {
	hosts := slices.SortedFunc(maps.Keys(binds), func(a, b string) int {
		return cmp.Compare(binds[a], binds[b]) // sort by the container mount
	})
	mounts := make([]docker.Mount, 0, len(hosts))
	for _, host := range hosts {
		mounts = append(mounts, docker.NewBind(host, binds[host]).ReadOnly())
	}
	return mounts
}

// guiAppDataBinds renders the run's GUI app's data binds like the cli's — none
// without a run naming one; the host side is the run's own mode tree
func (rm *RunMap) guiAppDataBinds(isProxied bool) []docker.Mount {
	if !rm.cfg.HasGUIApp() {
		return nil
	}
	app := rm.cfg.VNC.GUIApp()
	return dataBinds(GUIAppDataDir(userdir.Dir(), app.Name, isProxied), app.Setup.DataBindMounts(isProxied))
}

// dataBinds renders an app's data bind mounts (host path → container path) as
// binds under its data dir, sorted for a deterministic spec
func dataBinds(dataDir string, mounts map[string]string) []docker.Mount {
	out := make([]docker.Mount, 0, len(mounts))
	for _, hostPath := range slices.Sorted(maps.Keys(mounts)) {
		out = append(out, docker.NewBind(filepath.Join(dataDir, hostPath), path.Join(pkginfo.ContainerHome, mounts[hostPath])))
	}
	return out
}

// shareBinds renders a share's bind at its container mount; the zero bind
// (host "") mounts nothing
func shareBinds(bind klean.ShareBind) []docker.Mount {
	if bind.HostPath == "" {
		return nil
	}
	return []docker.Mount{docker.NewBind(bind.HostPath, bind.ContainerPath)}
}

var rootOwnedVolumesMap = map[string]string{
	"ccbox-clis": install.DefaultRoot, // ccboxtools installs the coding CLI here at start
}

// rootOwnedVolumes returns the shared installation volumes, adding the GUI app root
// only for VNC runs.
func rootOwnedVolumes(serveVNC bool) map[string]string {
	if !serveVNC {
		return rootOwnedVolumesMap
	}
	volumeMap := maps.Clone(rootOwnedVolumesMap)
	volumeMap["ccbox-apps"] = install.AppsRoot // ccboxtools installs the GUI app here at start
	return volumeMap
}

// cacheVolumeSuffix tails every cache volume's name, keeping it clear of a same-named mask volume
const cacheVolumeSuffix = "-cache-default"

// sharedCacheVolumes are the generic volumes every project gets, runtime-independent
var sharedCacheVolumes = map[string]string{
	"cache": "/home/ccbox/.cache", // go-build + pip cache
	"local": "/home/ccbox/.local", // XDG data dir; its mise data dir is tmpfs-masked (miseDataMount)
	"tmp":   "/tmp",               // agent tmp workspace to try things out
}

// cacheVolumeNames maps volume name → container dir under the projectDir's slug: the
// shared volumes plus each runtime's, keyed by path.Base minus its leading dot
func cacheVolumeNames(projectDir string, cacheVolumes []string) map[string]string {
	volumes := make(map[string]string, len(sharedCacheVolumes)+len(cacheVolumes))
	for suffix, dir := range sharedCacheVolumes {
		volumes[volumeName(projectDir, suffix)+cacheVolumeSuffix] = dir
	}
	for _, dir := range cacheVolumes {
		volumes[volumeName(projectDir, strings.TrimPrefix(path.Base(dir), "."))+cacheVolumeSuffix] = dir
	}
	return volumes
}

// volumeName is the project-scoped volume name for suffix — cache volumes and mask volumes alike.
func volumeName(projectDir, suffix string) string {
	return "ccbox" + slug.Docker(projectDir) + "-" + slug.Docker(suffix)
}
