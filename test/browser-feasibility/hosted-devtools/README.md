# Hosted DevTools feasibility

The runner starts the pinned ungoogled Chromium over inherited pipes. It serves a synthetic page and an HTTPS viewer on separate ephemeral IPv4 loopback ports. Playwright opens the viewer with a disposable context. The viewer shows pixels captured from Chromium beside the upstream DevTools frontend. The probe uses a self-signed loopback certificate and Playwright's context-local TLS exception.

```bash
mkdir -p .browser-feasibility/devtools-worker
FIXTURE_TRACE=1 test/browser-feasibility/hosted-devtools/run.sh \
  .browser-feasibility/devtools-build/devtools-frontend \
  .browser-feasibility/ungoogled-chromium-159.0.8154.112-1-x86_64_linux/chrome \
  .browser-feasibility/devtools-worker chromium firefox webkit
```

Run the focused lifecycle and evaluation tests with `node test/browser-feasibility/hosted-devtools/bridge.test.mjs`. Use the worktree's installed Playwright and the pinned frontend checkout's installed `ws` dependency. The runner builds a deterministic archive from upstream's existing `out/Hosted` output, extracts it into a fresh private directory, and serves assets through the digest in its URL. The runtime profile and viewer profiles are temporary. Failure screenshots go in `SCRATCH`. The Linux test checks process sandbox status and looks for listening IP sockets owned by Chromium processes. `FIXTURE_TRACE=1` records method names and policy decisions.

## Native diagnostic workflow

The hosted workflow builds and verifies one archive on a native Linux x64 job. It carries `devtools.tar.gz` and the SRI-pinned `ws.tgz` as a short-lived Actions artifact. The Linux arm64, Intel macOS and Apple Silicon macOS jobs each stage the pinned full Chromium and run the inspector with Playwright's Chromium headless shell as the viewer.

Run the same consumer path with `bash test/browser-feasibility/run.sh --hosted ARTIFACT_DIR`. For an already verified native executable, use `bash test/browser-feasibility/hosted-devtools/run.sh --prebuilt ARTIFACT_DIR CHROMIUM SCRATCH chromium`. `BROWSER_DEVTOOLS_ARCHIVE_SHA256` is the required archive digest supplied by the producer in CI. With that variable unset the local wrapper expects the retained Linux archive digest. Both modes serve the real upstream frontend. Prebuilt mode verifies the exact canonical manifest, each member hash and the pinned `ws` SRI before extraction.

The fixture admits one cookie-authenticated WSS connection with the exact HTTPS Origin and an active control lease. It attaches the frontend to the same target ID used by the separate capture session. Explicit method checks gate remote commands, and CDP session events come only from the private page attachment and admitted dedicated workers. The synthetic worker policy requires an attach event on the page's own session and the exact same-origin worker script URL. Ordinary same-origin iframes are part of the page session. A guessed attachment ID never changes the fixture-selected target. Page events keep context, response and storage grants bound to the current frame document. A frame replacement or departure retires its grants and those of its descendants. The fixture supplies evaluation authority flags, and accepts a context only while it belongs to the owned document. Production login leases, general descendant authorization and production capture coordination remain separate acceptance checks.

## Release integration

Build on a pinned Linux toolchain with the Chromium engine's DevTools `DEPS` revision and a pinned depot_tools bootstrap. Run `devtools_frontend_resources` with bundling enabled. Package the generated GRD inventory and upstream license notices with `packaging/browser-devtools.sh`. Rebuild independently in the same pinned toolchain before publishing. Compare the archives byte-for-byte, retain the source and tool revisions with the build evidence, and publish the exact bytes at a versioned asset name containing the full archive SHA-256. Treat a digest-addressed name as immutable across daemon releases.

Compile the runtime catalog after the asset digest and URL are known. Each per-platform Chromium entry points to the frontend for that exact Chromium engine revision. Authenticate the archive before extraction, verify its manifest and reject unexpected paths and links, then activate the runtime, its frontend and their receipt together. The active receipt supplies both the authenticated static route's digest and files. Keep the prior verified runtime and matching inspector for rollback and deferred upgrades. The production WSS policy needs an exact host and port from the validated viewer authority, with the same login and control lease checks used by native capture and input. The fixture replaces the upstream inspector CSP meta tag during serving so the response header is the single effective CSP. Preserve pristine bytes in the archive.
