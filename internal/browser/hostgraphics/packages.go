package hostgraphics

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// PackageInstalled reads dpkg's public status file directly. dpkg-query also
// loads trigger metadata, which can require permissions that SessionBay lacks.
func PackageInstalled(name string) (bool, error) {
	pkg, arch, ok := strings.Cut(name, ":")
	if !ok || pkg == "" || arch == "" {
		return false, fmt.Errorf("expected an architecture-qualified package name, got %q", name)
	}
	file, err := os.Open("/var/lib/dpkg/status")
	if err != nil {
		return false, err
	}
	defer file.Close()
	return packageStatus(file, pkg, arch)
}

func packageStatus(input io.Reader, pkg, arch string) (bool, error) {
	type record struct{ pkg, arch, state string }
	var current record
	installed := func() bool {
		return current.pkg == pkg && current.arch == arch && current.state == "installed"
	}
	reader := bufio.NewReader(input)
	for {
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return false, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if installed() {
				return true, nil
			}
			current = record{}
		} else {
			field, value, _ := strings.Cut(line, ":")
			switch strings.ToLower(field) {
			case "package":
				current.pkg = strings.TrimSpace(value)
			case "architecture":
				current.arch = strings.TrimSpace(value)
			case "status":
				if words := strings.Fields(value); len(words) == 3 {
					current.state = words[2]
				}
			}
		}
		if err != nil {
			return installed(), nil
		}
	}
}
