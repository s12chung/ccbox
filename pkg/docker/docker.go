// Package docker drives the devbox lifecycle (build/run) over the Docker Engine SDK.
package docker

import (
	"github.com/docker/docker/api/types/filters"

	"github.com/s12chung/ccbox/pkg/util/slug"
)

const (
	maxTagLen      = 128
	imageTagPrefix = "latest"
	imageTag       = "s12chung/ccbox:" + imageTagPrefix
)

// ImageFor returns the devbox image tag, treating an empty imageProjectDir as globally scoped.
func ImageFor(imageProjectDir string, serveVNC bool) string {
	suffix := ""
	if serveVNC {
		suffix = "-vnc"
	}
	return imageTag + slug.DockerMax(imageProjectDir, maxTagLen-len(imageTagPrefix)-len(suffix)) + suffix
}

const (
	ccboxLabelKey         = "ccbox"
	ccboxProjectLabelKey  = "ccbox.project"
	ccboxGlobalLabelKey   = "ccbox.global"
	ccboxHasProxyLabelKey = "ccbox.has_proxy"

	trueLabelValue = "true"
)

// defaultLabels treats an empty resourceProjectDir as globally scoped.
func defaultLabels(resourceProjectDir string) map[string]string {
	labels := map[string]string{ccboxLabelKey: trueLabelValue}
	if resourceProjectDir == "" {
		labels[ccboxGlobalLabelKey] = trueLabelValue
	} else {
		labels[ccboxProjectLabelKey] = resourceProjectDir
	}
	return labels
}

func labelFilters(projectDir string, global, all bool) filters.Args {
	args := filters.NewArgs(filters.Arg("label", ccboxLabelKey+"="+trueLabelValue))
	switch {
	case global:
		args.Add("label", ccboxGlobalLabelKey+"="+trueLabelValue)
	case !all:
		args.Add("label", ccboxProjectLabelKey+"="+projectDir)
	}
	return args
}
