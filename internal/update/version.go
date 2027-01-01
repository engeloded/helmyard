// Package update finds a newer release of the app, fetches it and keeps the record of an update.
// What an update does to the machine is in package install.
//
// It asks one fixed place on the web, and says no more there than that some SessionBay asks. Nothing
// is installed by itself: the user approves one version, and that one is fetched.
package update

import (
	"regexp"
	"slices"
	"strconv"
)

var releaseVersion = regexp.MustCompile(`^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$`)

func parse(version string) ([]int, bool) {
	m := releaseVersion.FindStringSubmatch(version)
	if m == nil {
		return nil, false
	}
	parts := make([]int, 3)
	for i := range parts {
		parts[i], _ = strconv.Atoi(m[i+1]) // nine digits at most
	}
	return parts, true
}

// IsRelease reports whether this is the version of a release, x.y.z. A build from the source has
// another one, and is never updated.
func IsRelease(version string) bool {
	_, ok := parse(version)
	return ok
}

// Newer reports whether version is a release after the release current.
func Newer(version, current string) bool {
	a, ok := parse(version)
	b, also := parse(current)
	return ok && also && slices.Compare(a, b) > 0
}
