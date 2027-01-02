# Native Browser and hosted DevTools acceptance

Build SessionBay with `make build` and install the Playwright viewers to be tested. Run the native inspector check through authenticated Browser setup with a private profile.

```sh
SESSIONBAY_INSPECTOR_RESULTS=/tmp/sessionbay-inspector-results \
web/node_modules/.bin/playwright test --config test/browser/inspector/playwright.config.ts \
  --project chromium --project firefox
```

The `webkit` project runs the same check with a WebKit viewer. The inspected site always runs in the native Chromium process. Set `SESSIONBAY_E2E_BIN` to point to a specific SessionBay build.

To reuse already verified assets, set both `SESSIONBAY_INSPECTOR_RUNTIME` to the verified native runtime directory and `SESSIONBAY_INSPECTOR_FRONTEND` to the matching verified hosted frontend archive. Use the runtime directory layout from `internal/browser/runtime/releases.go`. This path stages copies of the supplied artifacts into the test's private data directory.

The test uses the existing E2E daemon and login fixtures, serves a disposable loopback site, and exercises the real Browser stream and inspection routes.

The Chromium project also checks Browser responsiveness in two visible workspace panes. It confirms intermediate scroll
positions from the displayed pixels, scrolls a second pane while the server holds a document response, and supersedes that
navigation in the first pane. It also checks that a phone-sized touch viewer gates Browser. Pass `responsiveness.spec.ts`
before the flags above to run this check alone.

The same spec compares rendered scroll motion through SessionBay with direct use of the installed, pinned Chromium.
Both paths use the same article and content viewport. The test injects wheel input at 60 Hz and 24 px per event.
Each trial pauses briefly at the turning point before sending the reverse gesture.
The wheel has a thread of its own, as the streamed images hold up that of the test. For it, both browsers open a
debugging port on 127.0.0.1 during the run, without a login. It runs three scenarios.

- **Ordinary scroll** uses the standalone Browser page at desktop size. The gesture scrolls down for two seconds and
  up for one second.
- **Sustained iframe churn** uses two adjacent Browser panes. While one pane holds a navigation open, the measured page
  appends four iframes per animation frame for 45 batches.
- **Instantaneous iframe burst** uses the same two panes and appends all 180 iframes on the first scroll event. This
  synchronously stalls the renderer. The gate checks early motion, visible progress during the input window, and
  recovery during active reverse motion. It reports direct Chromium's observed fixed-window cadence and warns below ten
  positions. The paired cadence gate uses at least ten reference positions in its denominator.

The limits are in `motionLimits` in `responsiveness.spec.ts`: for direct Chromium, for the stream, and for what the stream
may add. They have headroom over the slowest healthy runs on hosted machines, where direct Chromium loses frame time too.
So they catch a stall or a large regression. For smaller changes compare the measurements that each run uploads.

Both iframe scenarios scroll down for one second and up for half a second. Every scenario requires ordered motion
around the observed turn and exact net displacement on the 12 px ruler. The expected peaks and net displacement are
2,880 and 1,440 px for ordinary scroll and 1,440 and 720 px for each iframe scenario. The final position must be
exact, 500 ms after the last input. The peak must be exact too, except in the burst: there
it may fall short by four 24 px wheel steps, when a busy machine skips the frames at the turn. The fixture reads native scroll positions passively on both paths. Forward
frames can arrive late and still be in order. Time from reverse input to first visible reverse is checked against
absolute and paired limits.
Ordinary scrolling and sustained churn each use three fixed direct/SessionBay pairs. The instantaneous burst uses one
pair. Every trial checks direct-browser health, input pacing, exact visible final positions, direction, and hard stream
limits on start, reversal, stalls, and the final position. Cadence and p95 delay use the median of the fixed trials.
Relative checks use the median of differences or ratios calculated inside each pair. Both iframe profiles check
the fixed input-window reverse counts and gaps and the active reverse rate after the visible turn.

For ordinary reverse scrolling, the cadence gate measures distinct positions from the first visible reverse frame
through the final position. It divides the number of intervals by the time between those two frames. Reverse p95
gaps use the same interval series. The original fixed input-window counts and gaps remain in the report, and the
fixed-window maximum gap and visible turn and settling deadlines still apply to every trial.

The active reverse comparison requires a paired median of at least half of direct Chromium's rate. One observed
position over the one-second ordinary reverse gesture is about 1 Hz. The gate compares measured rates without a
one-sample allowance. In the retained shorter trials before state-packet deduplication, direct Chromium showed 58 Hz. SessionBay showed 40.0, 42.0,
and 52.3 Hz, for a paired median of 72.4%. Two complete runs with state-packet deduplication reached paired medians
of 86.3% and 93.1%. Added p95 landmark latency was 44.3 ms and 47.2 ms, within the then-current 50 ms limit.

The JSON for each scenario includes every trial, the median, and the worst observation, including the maximum
individual landmark latency, along with the input times,
rendered positions, WebSocket frame arrivals, counts of frame and state packets during input, and the native
document's last reported scroll end. The required comparison scores a pixel ruler sampled from a private Linux
display. Its results cover loopback, the tested viewports, and synthetic wheel input.

Native viewport reports carry the document start time and resize revision. The fixture rejects stale deliveries
so the displayed raster must match the latest accepted native size.

The JSON reports sanitized graphics modes for the measurement browsers. On Linux, set
`SESSIONBAY_INSPECTOR_DIRECT_VULKAN=1` for a diagnostic comparison that launches direct Chromium with the native
runtime's Vulkan flags. The standard comparison uses the direct browser's default graphics mode.

The required `Browser / visible scroll motion` CI job runs `run-display.sh` against the normal `make build` binary
and applies the same motion and control thresholds to all three scenarios. The iframe burst runs only where CI runs
everything: every night, by hand, for a release and for a change of a sensitive area. It measures the shared runner as
much as Browser, so a reduced run sets `SESSIONBAY_INSPECTOR_BURST=skip`; without that value it runs. When it fails in a
nightly, look for the cause and do not raise the limits. It uploads the required reports as
`browser-scroll-motion-RUNNER`. A companion runs the same gesture and checks with Chromium's headless screencast
observer, which adds another capture and JPEG encode while the gesture is active. CI records the companion
exit code and reports as diagnostic data. The hosted functional job still uses a coverage-instrumented build.

To repeat the required Linux display measurement, install Xvfb, a C compiler and the X11 headers
(`xvfb`, `gcc` and `libx11-dev` on Ubuntu), then run `test/browser/inspector/run-display.sh`.
It starts an authenticated private Xvfb display with TCP disabled and launches both pinned Chromium viewers
headful. A temporary marker locates the foreground page before timing. An external X11 client then reads the
same 160×1 pixel ruler at 240 polls per second in both paths and records only positions and timing.
The reported sample rate is the poll rate in this mode. Cadence still counts distinct visible scroll positions.
Each run checks that the sampler stayed live through settling, the ruler geometry stayed fixed, and
the decoded samples cover the whole gesture without acquisition gaps over two 60 Hz display ticks.
All existing input, workload, viewport and display thresholds apply.
Set `SESSIONBAY_INSPECTOR_RESULTS` to separate its JSON reports and `display-result.txt` exit status
from the headless results.
