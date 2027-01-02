# Native Browser LAN acceptance

Run on a disposable Linux VM, such as the Ubuntu 22.04 GitHub-hosted runner. The runner needs passwordless `sudo`, Linux network and PID namespaces, iproute2, util-linux, GNU coreutils, curl, Python 3, tmux, and the system dependencies for Chromium. Run the commands as the normal runner user. The private daemon downloads and verifies the pinned native Chromium and DevTools pair using the existing installation API.

```sh
npm ci --prefix web --ignore-scripts
make build
web/node_modules/.bin/playwright install --with-deps chromium
bash test/browser/lan/run.sh
```

Set `SESSIONBAY_E2E_BIN` to select a specific build and `SESSIONBAY_LAN_RESULTS` to retain Playwright failure artifacts outside the private temporary directory. Allow up to 13 minutes for the test, including the runtime download. The run logs the checkout commit, veth addresses and route, exact HTTP preflight, installed runtime version, and observed Browser results. Use a binary built from that checkout when collecting commit-specific evidence.

The daemon binds a free loopback port in the runner network and uses its own home, data, configuration, profile and tmux socket. The synthetic site binds a different private IPv4 address inside a new network namespace, reached by a dedicated veth pair. The test creates only the namespace, pair and their connected subnet route. It leaves existing links, firewall policy and default routes alone. The fixture has its own lifetime limit and exits when the runner closes its pipe. An enclosing PID namespace bounds the viewer and all its descendants, including the detached daemon.

The direct preflight requests the same URL that will be typed into Browser. The test checks the guest log for zero additional hits after the approval prompt and cancellation, then uses **Allow and open**. The committed native title, distinctive pixels in the streamed image, and the guest's HTTP 200 from the daemon-side veth address all have to match.
