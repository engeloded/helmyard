import { DEFAULT_PALETTE, PALETTES } from '../lib/palette';
// The PWA's manifest and build settings. src/sw.ts is the service worker.
// The installed app starts at night in the usual palette; the page then paints its own
// (src/lib/palette.ts).
export const DARK_BG = PALETTES[DEFAULT_PALETTE].dark;
export const pwaManifest = {
    name: 'SessionBay',
    short_name: 'SessionBay',
    description: 'Start, watch and answer the AI coding sessions on your own machine.',
    start_url: '/',
    scope: '/',
    display: 'standalone',
    orientation: 'any',
    theme_color: DARK_BG,
    background_color: DARK_BG,
    // The menu of the app's icon in the dock or the taskbar, where the browser has one.
    shortcuts: [
        { name: 'New window', url: '/', icons: [{ src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png' }] },
        { name: 'Editor', url: '/editor', icons: [{ src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png' }] },
    ],
    icons: [
        { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png' },
        { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png' },
        { src: '/icons/maskable-192.png', sizes: '192x192', type: 'image/png', purpose: 'maskable' },
        { src: '/icons/maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
    ],
};
// What of the build is kept for offline use. No API answer is: /api/ never falls back to the shell.
export const pwaWorkbox = {
    // Precache the app shell (built assets + index.html + icons). The plugin's
    // default glob is **/*.{js,css,html} — we extend it to include the icon
    // PNGs and any bundled fonts so the shell is fully offline-ready.
    globPatterns: ['**/*.{js,css,html,svg,png,ico,woff,woff2}'],
    // The SPA shell fallback for client-side routes (e.g. /sessions/$id,
    // /tasks). /api/* is DENIED here AND is registered as a more-specific route
    // by the daemon's HTTP mux — so it never reaches the navigateFallback
    // anyway; nor does /vscode/, which is the editor's. Belt + braces: the denylist is the second line of defense.
    navigateFallback: 'index.html',
    navigateFallbackDenylist: [/^\/api\//, /^\/vscode(\/|$)/],
};
export const pwaConfig = {
    // injectManifest: the daemon's Web-Push transport (G13) needs a SW that
    // handles `push` + `notificationclick`. generateSW emits a Workbox-only SW
    // (precache + runtime-cache) that silently drops pushes — so we ship a
    // custom SW (src/sw.ts) that owns those handlers while reusing Workbox
    // precaching + app-shell precaching.
    strategies: 'injectManifest',
    // srcDir + filename resolve to the SW entry the plugin compiles. The SW
    // source lives at src/sw.ts (a sibling of the app's main.tsx); the built
    // output lands at dist/sw.js.
    srcDir: 'src',
    filename: 'sw.ts',
    // The workbox-build injectManifest options (swSrc/swDest are the plugin's
    // own resolution; globDirectory is the build output the precache glob
    // scans). The runtime precache manifest is INJECTED into src/sw.ts as
    // self.__WB_MANIFEST at build time.
    injectManifest: {
        swSrc: 'src/sw.ts',
        swDest: 'dist/sw.js',
        globDirectory: 'dist',
        globPatterns: ['**/*.{js,css,html,svg,png,ico,woff,woff2}'],
        maximumFileSizeToCacheInBytes: 3 * 1024 * 1024,
        // The order in which a disk lists its files must not change the build.
        manifestTransforms: [
            (entries) => ({ manifest: entries.toSorted((a, b) => (a.url < b.url ? -1 : a.url > b.url ? 1 : 0)) }),
        ],
    },
    // 'prompt' (not 'autoUpdate'): under autoUpdate, virtual:pwa-register's
    // onNeedRefresh callback NEVER fires (the plugin's own generated code
    // silently calls updateSW() for you), so a new build parked in `waiting` had
    // nothing to surface it to the user — the "nothing changed after deploy"
    // incident. 'prompt' fires onNeedRefresh so src/pwa/registerSW.ts can wire it
    // to a user-initiated Toast ("Reload") instead of a silent/never update.
    registerType: 'prompt',
    // Register the SW explicitly in src/main.tsx (via virtual:pwa-register) so
    // the wiring is unit-testable. Setting injectRegister:false keeps the plugin
    // from injecting its own <script> into index.html.
    injectRegister: false,
    includeAssets: ['icons/icon-192.png', 'icons/icon-512.png'],
    manifest: pwaManifest,
    // The browser asks for a manifest without credentials, a client certificate included, unless told.
    useCredentials: true,
    // workbox is read by the test suite (the typed SOURCE OF TRUTH for the
    // GET-only + /api denylist invariants). Under injectManifest the plugin
    // reads globPatterns + navigateFallback from the injectManifest block
    // above; pwaWorkbox stays as the test-facing contract.
    workbox: pwaWorkbox,
    devOptions: {
        // Never enable the SW in `vite dev` — only the built bundle (the one the
        // daemon serves) should be installable. This keeps the dev HMR pipeline
        // free of SW-caching surprises.
        enabled: false,
    },
};
