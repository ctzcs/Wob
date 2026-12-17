package version

import "strings"

// AppVersion is the semantic version of Wob.
// Keep this aligned with mygo.json ("version") and package.json ("version"),
// or override at link time via -ldflags "-X wob/internal/version.AppVersion=x.y.z".
var AppVersion = "0.1.0"

// Normalized returns the version without a leading "v".
func Normalized() string {
	return strings.TrimPrefix(strings.TrimSpace(AppVersion), "v")
}
