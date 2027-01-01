# Safari viewer smoke

Run on a disposable GitHub-hosted `macos-15` runner with the checkout's Go
and Node toolchains and Python 3. Use a 20-minute job timeout.

```sh
command -v tmux >/dev/null || brew install tmux
make build
SESSIONBAY_SAFARI_HOSTED=1 python3 -B test/browser/safari/smoke.py
```

With the opt-in and GitHub-hosted macOS environment present, the script runs
`sudo -n /usr/bin/safaridriver --enable` and starts the built-in driver as the
runner user. The driver needs the runner's GUI session. The smoke runs one Safari
session and uses Python's standard library for
[WebDriver](https://www.w3.org/TR/webdriver/) commands.

The script starts the checkout's daemon with temporary home, data, tmux socket,
and Chromium profiles. It logs Safari in with a fresh CLI-generated code and
uses the authenticated Settings API to download and verify the checkout's
pinned Chromium and activate its matched DevTools bundle. The runner needs
access to the pinned release asset and macOS signature and notarization checks.

The test proves that Safari rejects a target iframe that sends framing
restrictions, while Browser can open the same target from a bare loopback
address after approval. It samples fixture colors from the decoded stream before
and after clicking a link through the pixel viewer. The hosted DevTools iframe
must then display the navigated page's unique DOM marker in Elements.
