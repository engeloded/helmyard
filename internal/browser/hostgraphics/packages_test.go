package hostgraphics

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

func TestPackageStatus(t *testing.T) {
	const prefix = "Package: mesa-vulkan-drivers\n"
	const installed = "Status: install ok installed\n"
	for _, tt := range []struct {
		name, status string
		want         bool
	}{
		{"absent", "Package: another-package\nArchitecture: amd64\n" + installed, false},
		{"foreign architecture only", prefix + "Architecture: i386\n" + installed, false},
		{"long metadata field", "Package: another-package\nProvides: " + strings.Repeat("dependency, ", 8000) +
			"\n\n" + prefix + "Architecture: amd64\n" + installed, true},
		{"native record follows foreign record", prefix + "Architecture: i386\n" + installed + "\n" +
			prefix + "Architecture: amd64\n" + installed, true},
		{"held installed package", prefix + "Architecture: amd64\nStatus: hold ok installed", true},
		{"leftover config", prefix + "Architecture: amd64\nStatus: deinstall ok config-files\n", false},
		{"unpacked", prefix + "Architecture: amd64\nStatus: install ok unpacked\n", false},
		{"continuation is not a field", prefix + "Architecture: amd64\nStatus: deinstall ok config-files\nDescription: sample\n Status: install ok installed\n", false},
		{"records stay separate", prefix + "Status: install ok installed\n\nPackage: another-package\nArchitecture: amd64\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := packageStatus(strings.NewReader(tt.status), "mesa-vulkan-drivers", "amd64")
			if err != nil || got != tt.want {
				t.Fatalf("installed = %t, err = %v, want %t", got, err, tt.want)
			}
		})
	}
}

func TestUnreadablePackageStatus(t *testing.T) {
	failure := errors.New("status file read failed")
	if installed, err := packageStatus(iotest.ErrReader(failure), "mesa-vulkan-drivers", "amd64"); installed || !errors.Is(err, failure) {
		t.Fatalf("installed = %t, err = %v", installed, err)
	}
}
