package runtime

import "strings"

// The offered version may advance independently of installed runtime pairs.
const chromiumVersion = "159.0.8154.112"

type upstreamRelease struct {
	version, revision, frontendDigest string
	digests                           map[string]string
}

// Keep previously shipped entries when adding an offer. The active pointer may
// refer to one after a SessionBay update, until the user confirms a runtime update.
var chromiumCatalog = []upstreamRelease{{
	version:        "159.0.8154.112",
	revision:       "@320e043c27115e490236803d38a3bac84239eff5",
	frontendDigest: "578a821855ce7f1d3f6f3bace58d23c36aa1de5d164aaab89f321b5f50ba244f",
	// Publisher release asset inventories:
	// https://github.com/ungoogled-software/ungoogled-chromium-portablelinux/releases/expanded_assets/159.0.8154.112-1
	// https://github.com/ungoogled-software/ungoogled-chromium-macos/releases/expanded_assets/159.0.8154.112-1.1
	digests: map[string]string{
		"linux/amd64":  "d80a20197637712e6d93d28803e7dc24fff72e567571284d6c6c5a5f3bceff1c",
		"linux/arm64":  "e9f0e5a44392b911ab0a09c5d495cc36f937665fc0351cfdb438ed379b609b6c",
		"darwin/amd64": "20404585203e09d88fe4244db1ce05dfbfce523b6adfae7454ad0e83b55302e8",
		"darwin/arm64": "fa9340288e7609d1d345ac5a35482aef088353e3fd5845c9fc708f92ffda7ee8",
	},
}}

type release struct {
	version        string
	url            string
	digest         string
	archivePrefix  string
	executable     string
	revision       string
	frontendDigest string
}

func releasesFor(catalog []upstreamRelease, goos, goarch string) map[string]release {
	releases := make(map[string]release)
	for _, upstream := range catalog {
		if digest, ok := upstream.digests[goos+"/"+goarch]; ok {
			releases[upstream.version] = upstream.platformRelease(digest, goos, goarch)
		}
	}
	return releases
}

func offeredRelease(goos, goarch string) (release, bool) {
	offer, ok := releasesFor(chromiumCatalog, goos, goarch)[chromiumVersion]
	return offer, ok
}

func (u upstreamRelease) platformRelease(digest, goos, goarch string) release {
	arch := strings.Replace(goarch, "amd64", "x86_64", 1)
	const upstream = "https://github.com/ungoogled-software/ungoogled-chromium-"
	if goos == "linux" {
		tag := u.version + "-1"
		prefix := "ungoogled-chromium-" + tag + "-" + arch + "_linux"
		return release{
			version: u.version,
			url:     upstream + "portablelinux/releases/download/" + tag + "/" + prefix + ".tar.xz",
			digest:  digest, archivePrefix: prefix, executable: "chrome", revision: u.revision, frontendDigest: u.frontendDigest,
		}
	}
	tag := u.version + "-1.1"
	return release{
		version: u.version,
		url:     upstream + "macos/releases/download/" + tag + "/ungoogled-chromium_" + tag + "_" + arch + "-macos.dmg",
		digest:  digest, executable: "Chromium.app/Contents/MacOS/Chromium", revision: u.revision, frontendDigest: u.frontendDigest,
	}
}
