package runtime

import "strings"

const (
	chromiumVersion  = "159.0.8154.112"
	chromiumRevision = "@320e043c27115e490236803d38a3bac84239eff5"
)

type release struct {
	url           string
	digest        string
	archivePrefix string
	executable    string
	revision      string
}

func offeredRelease(goos, goarch string) (release, bool) {
	// Pinned to the publisher's GitHub release asset inventory:
	// https://github.com/ungoogled-software/ungoogled-chromium-portablelinux/releases/expanded_assets/159.0.8154.112-1
	// https://github.com/ungoogled-software/ungoogled-chromium-macos/releases/expanded_assets/159.0.8154.112-1.1
	digests := map[string]string{
		"linux/amd64":  "d80a20197637712e6d93d28803e7dc24fff72e567571284d6c6c5a5f3bceff1c",
		"linux/arm64":  "e9f0e5a44392b911ab0a09c5d495cc36f937665fc0351cfdb438ed379b609b6c",
		"darwin/amd64": "20404585203e09d88fe4244db1ce05dfbfce523b6adfae7454ad0e83b55302e8",
		"darwin/arm64": "fa9340288e7609d1d345ac5a35482aef088353e3fd5845c9fc708f92ffda7ee8",
	}
	digest, ok := digests[goos+"/"+goarch]
	if !ok {
		return release{}, false
	}
	arch := strings.Replace(goarch, "amd64", "x86_64", 1)
	const upstream = "https://github.com/ungoogled-software/ungoogled-chromium-"
	if goos == "linux" {
		tag := chromiumVersion + "-1"
		prefix := "ungoogled-chromium-" + tag + "-" + arch + "_linux"
		return release{
			url:    upstream + "portablelinux/releases/download/" + tag + "/" + prefix + ".tar.xz",
			digest: digest, archivePrefix: prefix, executable: "chrome", revision: chromiumRevision,
		}, true
	}
	tag := chromiumVersion + "-1.1"
	return release{
		url:    upstream + "macos/releases/download/" + tag + "/ungoogled-chromium_" + tag + "_" + arch + "-macos.dmg",
		digest: digest, executable: "Chromium.app/Contents/MacOS/Chromium", revision: chromiumRevision,
	}, true
}
