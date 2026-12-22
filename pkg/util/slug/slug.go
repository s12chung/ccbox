// Package slug slugifies paths for use in names (volume names, host dirs).
package slug

import (
	"crypto/sha256"
	"encoding/base64"
	"math"
	"regexp"
	"strings"
)

// Path slugifies a path: "-" doubles to "--", then "/" becomes "-" (e.g.
// /Users/me/a-b → -Users-me-a--b)
func Path(p string) string {
	return strings.ReplaceAll(strings.ReplaceAll(p, "-", "--"), "/", "-")
}

// Docker replaces invalid characters in Path with "_" and appends a hash
// of the original path to distinguish otherwise identical slugs.
func Docker(p string) string { return DockerMax(p, math.MaxInt) }

var invalidChars = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

const middle = "--"

// DockerMax limits Docker to maxLen bytes. Truncated slugs keep both ends around
// "--". An empty path has no slug.
func DockerMax(p string, maxLen int) string {
	if p == "" || maxLen <= 0 {
		return ""
	}
	s := invalidChars.ReplaceAllString(Path(p), "_")
	sum := sha256.Sum256([]byte(p))
	suffix := "-" + base64.RawURLEncoding.EncodeToString(sum[:4])[:5]
	if len(s)+len(suffix) <= maxLen {
		return s + suffix
	}

	keep := maxLen - len(middle) - len(suffix)
	if keep < 2 {
		return suffix[:min(maxLen, len(suffix))]
	}
	left := keep / 2
	return s[:left] + middle + s[len(s)-(keep-left):] + suffix
}
