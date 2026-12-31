# Hosted DevTools acceptance

Build Helmyard with `make build` and install the Playwright viewers to be tested. Run the native inspector check through authenticated Browser setup with a private profile.

```sh
HELMYARD_INSPECTOR_RESULTS=/tmp/helmyard-inspector-results \
web/node_modules/.bin/playwright test --config test/browser/inspector/playwright.config.ts \
  --project chromium --project firefox
```

The `webkit` project runs the same check with a WebKit viewer. The inspected site always runs in the native Chromium process. Set `HELMYARD_E2E_BIN` to point to a specific Helmyard build.

To reuse already verified assets, set both `HELMYARD_INSPECTOR_RUNTIME` to the verified native runtime directory and `HELMYARD_INSPECTOR_FRONTEND` to the matching verified hosted frontend archive. Use the runtime directory layout from `internal/browser/runtime/releases.go`. This path stages copies of the supplied artifacts into the test's private data directory.

The test uses the existing E2E daemon and login fixtures, serves a disposable loopback site, and exercises the real Browser stream and inspection routes.
