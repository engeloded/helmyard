# Native Browser split feasibility

This fixture builds Helmyard from checkpoint `00f524d1b59a2735b145bb45e0b040bf2d90b85c`. It reuses `web/e2e/setup.ts` to start a private daemon and a fake Codex agent. Playwright opens Browser from the session's **Split → Something else…** menu. It mounts a test viewer in that real Browser pane and sends mouse and keyboard actions through it.

A private stdin/stdout bridge uses the checkpoint's native Chromium CDP pipe, response policy, authenticated fixed-route proxy and trusted `_blank` handler. The viewer decodes JPEGs into a canvas. The test samples pixel changes, checks trusted input and pointer events in the native page, and confirms that the link commits on a second origin while keeping the original target and top-level frame. Both fixtures reply with `frame-ancestors 'none'` and `X-Frame-Options: DENY`. The test confirms that the viewer made no request to either origin. The fake-agent terminal also receives real keyboard input. Production viewer transport and DevTools use separate checks.

The bridge emits a unique trace marker from each committed top-level document and checks that Chromium lists the marker's PID as a live renderer. Linux requires `NoNewPrivs: 1`, seccomp filter mode and more loaded filters on each traced renderer than on the owned browser. Darwin requires Seatbelt status 1 for the traced renderer PID and 0 for the owned browser PID. The query uses CPython's standard `ctypes` module on the native runner. [Chromium Seatbelt status query at the pinned engine revision](https://github.com/chromium/chromium/blob/320e043c27115e490236803d38a3bac84239eff5/sandbox/mac/seatbelt.cc)

## Run on the host

Use the exact release artifact and native verification in `test/browser-feasibility/run.sh`. The native staging interface for the split is:

```sh
bash test/browser-feasibility/run.sh --split
```

The native launcher calls the following command before releasing the verified executable. The same command can use an already verified local artifact.

```sh
bash test/browser-feasibility/workspace/run.sh /absolute/path/to/staged/chromium
```

The checkout must contain the pinned checkpoint commit for `git archive`. Use `macos-15` for arm64 and `macos-15-intel` for x86_64. The split runner confirms the pinned engine revision and checks the app's signature, notarization, signer and native architecture on macOS. Prerequisites are Node 22.22.2 or newer in the 22.x line, Go 1.26.12, native CPython 3.11 or newer, and tmux 3.2 or newer. From `web`, run `npm ci --ignore-scripts` and `npx playwright install chromium` to install the client from the locked Playwright package. On Ubuntu, add `--with-deps` to the install command if system prerequisites are missing. Set `PLAYWRIGHT_BROWSERS_PATH` if the client was installed outside Playwright's default cache.

Use a host execution context that allows Chromium's native sandbox. The runner stores its private build, profiles and test results under `.browser-feasibility/workspace-worker/`. Short temporary aliases keep both profile and tmux sockets within Unix path length limits. A scratch-only change to the E2E daemon helper tracks the actual child handle for cleanup on both Linux and Darwin. The test worker directly owns the Chromium and Python bridge children and relays their debugger bytes through inherited descriptors. It reaps each child through its own handle, even if the bridge stalls. A second test checks forced cleanup with two harmless processes that ignore EOF and SIGTERM. The command propagates the test suite's exit status.
