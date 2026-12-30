# Linux CEF core feasibility

This fixture qualifies one displayless Alloy page on two synthetic HTTP loopback
origins. The launcher authenticates a native CEF minimal SDK against the
[pins](pins.json), builds one helper and runs it as an unprivileged user with an
allowlisted environment, short private HOME, XDG and temporary paths, and a
disposable user, network and PID namespace. The namespace exposes only loopback.
The browser's own renderer sandbox must independently pass the attribution check.

## Run on native Linux

Use x86_64 or aarch64 Linux with unprivileged namespaces enabled. Ubuntu 22.04
and Debian have the necessary tools in their standard packages. Use CMake 3.21
or later, Ninja, a C and C++20 compiler, Python 3.10 or later, FFmpeg, iproute2,
util-linux and xz-utils. An Ubuntu 22.04 runner can use the following packages.

```text
build-essential cmake ninja-build python3 ffmpeg iproute2 util-linux xz-utils libx11-dev
libnss3 libnspr4 libatk1.0-0 libatk-bridge2.0-0 libatspi2.0-0
libglib2.0-0 libdbus-1-3 libcups2 libx11-6 libxext6 libxcomposite1
libxdamage1 libxfixes3 libxrandr2 libgbm1 libxkbcommon0 libpango-1.0-0
libcairo2 libasound2 libgtk-3-0 libudev1 fonts-liberation
```

Fetch the official minimal SDK from the worktree root. The same commands on a
native aarch64 host select the Linux ARM64 archive. The fixture verifies byte
count, publisher SHA-1 and pinned SHA-256 before extracting it.

```bash
core=test/browser-feasibility/cef/core
umask 077
output=$(mktemp -d /tmp/cef-core-evidence.XXXXXXXX)
url=$(python3 -I -c '
import json, platform, sys
print(json.load(open(sys.argv[1]))["linux"][platform.machine()]["url"])
' "$core/pins.json")
archive="$output/cef-sdk.tar.xz"
curl --disable --fail --show-error --silent --proto '=https' --max-time 240 \
  --max-filesize 294465436 --output "$archive" "$url"
"$core/run.sh" "$archive" "$output"
```

An already verified archive can be passed directly. The build accepts optional
absolute `CMAKE_BIN` and `NINJA_BIN` tool paths and `CEF_BUILD_JOBS` (default 4).
The runner prints `CEF_RESULT_DIR`. That directory retains `build/cef_probe`
with adjacent CEF libraries and resources, `build.log`, `core.log` and one
`.stderr` file per helper lifetime. A successful run writes `result.json`
with the engine and frontend pins, host details, both target IDs, per-document
renderer status, request counts and capture metrics. Failed checks return a
nonzero exit and leave their details in the logs.
Runtime profiles and XDG directories are rooted at a separate short
`/tmp/hcef.XXXXXXXX` path, independent of the checkout and CI output path.

For the other fixtures, reuse `$CEF_RESULT_DIR/build/cef_probe` in place with its
adjacent files, or invoke `build.sh SDK_ARCHIVE NEW_OUTPUT_DIRECTORY` and use
`NEW_OUTPUT_DIRECTORY/cef_probe`. The helper accepts inherited NUL-delimited
Chromium debugger pipes on descriptors 3 and 4, its private profile from
`CEF_PROBE_PROFILE` and fixture controls on stdin. The separate policy fixture
can supply `CEF_POLICY_PROXY_AUTH_FILE`, an owner-only regular file with three
lines containing proxy port, username and password. The helper offers Basic
credentials only for proxy challenges from `127.0.0.1` at that port. Launch the
policy fixture with `--disable-chrome-login-prompt` to route the pinned engine's
proxy challenge to the CEF callback. Its file chooser and download callbacks
cancel fixture requests.

## Checks and evidence boundaries

- The CEF observer and inherited pipe agree on one page with no native window.
  The renderer carrying each sampled top-level document has its own trace
  marker, belongs to the helper, has an additional seccomp filter and occupies
  distinct user, PID and network namespaces. The outer TCP and UDP table
  snapshots allow only the two fixture TCP listeners.
- Each helper lifetime supplies six seconds of decoded 720×400 CDP PNGs after
  resizing from 640×360. The fixture schedules one capture at a time at up to
  10 Hz and checks at least 4 decoded frames per second, animation changes, a
  maximum 1.25 s frame gap and trusted native pointer feedback in a decoded
  frame within 1 s. It reports capture and decode latency and counts CEF
  `OnPaint` callbacks as a separate observation. Trusted keyboard input enters
  two characters. These thresholds qualify local feasibility.
- The default Chromium popup policy stays active. Native `OnBeforePopup`
  vetoes activated requests from the top page, same-origin child and
  cross-site out-of-process child. Before clicking the cross-site button, the
  fixture decodes a child-specific marker from the top-level capture and
  confirms a fresh trusted CEF mouse move hit that button. Automatic script
  execution, positive destinations, zero denied-destination GETs, target discovery and native
  create/close callbacks exercise the early veto. A trusted real anchor
  commits in the same target through a fixture-owned isolated world. An
  untrusted script click does not qualify. Back triggers another fresh
  native veto.
- The first lifetime seeds the service worker. The next helper uses the same
  profile after a clean exit and loads worker-produced documents and assets
  without reseeding. The first reopen permits one document GET while requiring
  that the committed response came from the worker. Both reopened navigations
  require zero worker-asset GETs. The debugger attaches one owned dedicated
  worker. The known descendants from both helper lifetimes must exit.

## Publisher and release scope

The official Dec 22 artifacts use CEF `150.0.26+g3457369` and Chromium
`150.0.7871.323` on both architectures. The Spotify catalog channel is
`stable` for both entries, and the CEF branch policy calls M150 LTS. The upstream Chromium revision's
`DEPS` selects the DevTools revision and byte pins listed in the manifest.
The core runner records the frontend identity for pairing with the separate
hosted fixture. [Publisher catalog](https://cef-builds.spotifycdn.com/index.html)
· [CEF source pin](https://github.com/chromiumembedded/cef/blob/34573699afcaa0ef039de4fcd52ae1eff62fdd75/CHROMIUM_BUILD_COMPATIBILITY.txt)
· [Chromium frontend pin](https://chromium.googlesource.com/chromium/src/+/f9bafaff6cd140ac12949071a417ed464f9808c5/DEPS)

CEF lists M150 as a supported LTS branch with manually refreshed,
platform-agnostic fixes. Google's M150 advisory documents selected ChromeOS
backports. The Dec 30 publisher index still lists M150 .323, M156 Extended
.149 and M160 Beta for both architectures. Desktop Linux Stable is M159
.112, while CEF lists M158 among its unsupported branches. This establishes
the exact mechanism SDK supply and leaves applicability of recent fixes to
the Linux CEF build open. Public-site release qualification needs resolved
patch coverage, a maintained refresh path and native verification of the
final authenticated packages. Local x86_64 qualification has evidence.
Native aarch64 execution is pending. [CEF branch policy](https://chromiumembedded.github.io/cef/branches_and_building.html#current-release-branches-supported)
· [ChromeOS LTS advisory](https://chromereleases.googleblog.com/2026/12/?hl=en)
· [Desktop Linux Stable advisory](https://chromereleases.googleblog.com/2026/12/stable-channel-update-for-desktop_01147941507.html)
