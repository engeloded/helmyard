package procfs

import (
	"strings"
	"time"
)

// Boot is one run of the system that the processes here live in: a host, or a container,
// which can start again while its host goes on. No process outlives it.
type Boot struct {
	ID        string
	StartedAt time.Time
}

// SameBoot reports whether two ids name one boot. An id can be the kernel's id alone, as
// earlier versions recorded it and as it is with hidepid. Then only that part counts.
func SameBoot(a, b string) bool {
	kernelA, _, fullA := strings.Cut(a, "/")
	kernelB, _, fullB := strings.Cut(b, "/")
	return a == b || (fullA != fullB && kernelA == kernelB)
}
