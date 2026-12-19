package dmap

import (
	"path/filepath"

	"github.com/s12chung/ccbox/pkg/userdir"
	"github.com/s12chung/ccbox/pkg/util/slug"
	"github.com/s12chung/ccbox/tools/ccboxtools/pkg/pkginfo"
)

// CLIDataDir is a cli's data dir — ~/.ccbox/data/<cli-name> — where its data binds' seeds sit.
func CLIDataDir(userDir, cliName string) string { return filepath.Join(userDir, "data", cliName) }

// GUIAppDataDir is a gui app's data dir: ~/.ccbox/data/<app-name>/<mode> — each mode
// seeds and mounts its own tree, so a proxied seed never leaks into the plain env.
func GUIAppDataDir(userDir, appName string, isProxied bool) string {
	mode := "no-proxy"
	if isProxied {
		mode = "proxy"
	}
	return filepath.Join(userDir, "data", appName, mode)
}

// devboxLogPath is the devbox's own host log file, outliving any single run — one file per variant
// ~/.ccbox/logs/<project-slug>/devbox[-plain][-vnc].log
func devboxLogPath(projectDir string, serveVNC, isProxied bool) string {
	return logPath(projectDir, "devbox"+variantSuffix(serveVNC, isProxied)+".log")
}

// proxyLiveDir is the proxy's live dir on the host, bound whole so the
// allow file's rewrites reach the running proxy.
// ~/.ccbox/tmp/<project-slug>/proxy[-vnc]
func proxyLiveDir(projectDir string, serveVNC bool) string {
	return filepath.Join(userdir.Tmp(), slug.Path(projectDir), "proxy"+variantSuffix(serveVNC, true))
}

// proxyAllowPath is the rendered allow file within proxyLiveDir
// ~/.ccbox/tmp/<project-slug>/proxy[-vnc]/allow.txt
func proxyAllowPath(projectDir string, serveVNC bool) string {
	return filepath.Join(proxyLiveDir(projectDir, serveVNC), pkginfo.ProxyAllowFile)
}

// proxyLogPath is tinyproxy's host log file, outliving any single run — the proxy
// only serves the proxied variant, so there is no plain variant's file
// ~/.ccbox/logs/<project-slug>/proxy[-vnc].log
func proxyLogPath(projectDir string, serveVNC bool) string {
	return logPath(projectDir, "proxy"+variantSuffix(serveVNC, true)+".log")
}

// logPath is a run's host log file: ~/.ccbox/logs/<project-slug>/<filename>
func logPath(projectDir, filename string) string {
	return filepath.Join(userdir.Logs(), slug.Path(projectDir), filename)
}

// workspaceMount is the in-container workspace path: the WorkingDir and bind target for the project dir.
// /home/ccbox/<project-name>
func workspaceMount(projectDir string) string {
	return filepath.Join(pkginfo.ContainerHome, filepath.Base(projectDir))
}
