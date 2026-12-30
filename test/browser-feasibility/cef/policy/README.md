# CEF policy and hosted inspector feasibility

This Linux test starts one sandboxed, displayless Alloy CEF page. It runs the proxy, chooser, download and upstream DevTools checks on that same page. The core feasibility runner covers popup veto, service workers, trusted links and OSR separately.

Run with an unprivileged user, Python 3.12 or newer, Node 22, OpenSSL, util-linux `unshare` and iproute2. The host must permit nested user and network namespaces and a private PID namespace with its own procfs. Use the exact core helper built by `../core/build.sh` with its adjacent CEF runtime files. Supply the output of the pinned M150 frontend producer and the SHA-256 values from that run. The expected engine and frontend revisions, reviewed manifest and entry-page digests are also checked by the consumer.

```sh
export PLAYWRIGHT_BROWSERS_PATH=/path/to/provisioned/playwright-cache
test/browser-feasibility/cef/policy/run.sh \
  /path/to/build/cef_probe /path/to/devtools.tar.gz \
  ARCHIVE_SHA256 MANIFEST_SHA256 /path/to/ws-module-root
```

The viewer uses the repository's locked Playwright Chromium shell with its sandbox enabled. The module root contains a `package.json` and the staged `node_modules/ws` from the authenticated CI dependency or the pinned frontend checkout. Set `NODE_BIN` or `PYTHON_BIN` to select an explicitly provisioned executable. The runner stages the frontend and gives CEF and its viewer disposable profiles and private XDG, D-Bus and temporary paths.

The parent namespace has loopback and fixed synthetic fixtures. CEF runs in another loopback-only namespace. Its relay forwards through one private Unix socket to the parent fixture proxy, which authenticates requests and admits only the configured authorities. The test confirms a reachable same-address TCP decoy before CEF starts, then verifies that only the control request reached it, including after the proxy stops. The unauthenticated request receives 407. Valid proxied HTTP and a WebSocket upgrade exercise the positive path. A certificate error on an authenticated CONNECT tunnel must occur before an HTTPS request reaches the synthetic origin.

Trusted legacy single-file and directory inputs must reach the native chooser callback and return an empty selection. Separate trusted secure-context calls exercise the disabled open, save and directory picker APIs. A trusted HTTP download, trusted blob download and browser attachment navigation must reach the native download boundary. The test checks for the synthetic filenames and partial downloads under the disposable scratch path. Exact committed documents are traced to their CEF renderer PIDs before checking seccomp and namespace separation.

The hosted viewer loads the matched upstream frontend over its cookie- and Origin-checked local WebSocket bridge. It edits live CSS, evaluates Console, reads a Network response, pauses and resumes a Sources breakpoint, reads Application storage and a corroborated HttpOnly cookie, changes and restores the viewport, and observes the owned iframe and dedicated worker. Navigation and reconnect must preserve the CEF target ID and deliver another decoded capture. The debugger stays on inherited descriptors. The test checks the browser namespace for unexpected listeners and observes one CEF browser creation and closure.

This is a synthetic Linux feasibility fixture. Its egress evidence covers the exercised fixtures and namespace setup. The modern-picker evidence is API denial and the native chooser evidence covers legacy open and directory. The hosted transport is local HTTP/WS. Public browsing, deployment-wide egress, macOS, runtime distribution, and signed packaging require separate evidence.
