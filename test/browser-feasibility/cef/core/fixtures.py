"""Synthetic loopback fixture documents and positive request controls."""

import collections
import contextlib
import http.server
import json
import threading
from urllib.parse import urlsplit


DENIED = ("/automatic-popup", "/clicked-popup", "/frame-popup")
WORKER = """
self.addEventListener('install', event => event.waitUntil(self.skipWaiting()));
self.addEventListener('activate', event => event.waitUntil(self.clients.claim()));
self.addEventListener('fetch', event => {
  const path = new URL(event.request.url).pathname;
  if (event.request.mode === 'navigate' && path === '/worker-page') {
    event.respondWith(new Response(DOCUMENT, {headers:{
      'Content-Type':'text/html', 'X-Frame-Options':'DENY', 'Content-Security-Policy':"frame-ancestors 'none'"
    }}));
  }
  if (path === '/worker-asset') event.respondWith(new Response('worker-asset'));
});
"""
FRAME = """<!doctype html><title>Owned child frame</title>
<style>
body {margin:0}
button {position:absolute;left:24px;top:24px;width:140px;height:42px}
#cross-marker {position:absolute;left:0;top:0;width:20px;height:20px;background:#0b9cdf}
</style>
<button id="frame-popup">Open from child</button><script>
const button = document.querySelector('#frame-popup');
if (location.search === '?case=1') {
  document.body.append(Object.assign(document.createElement('div'), {id: 'cross-marker'}));
}
window.frameInput = [];
let sequence = 0;
for (const type of ['mousemove', 'mousedown', 'mouseup', 'click']) {
  button.addEventListener(type, event => {
    window.frameInput.push({
      sequence: ++sequence, type, trusted: event.isTrusted, target: event.target.id,
      x: event.clientX, y: event.clientY, active: navigator.userActivation.isActive
    });
    if (window.frameInput.length > 16) window.frameInput.shift();
  });
}
button.onclick = event => {
  window.attempt = [event.isTrusted, navigator.userActivation.isActive];
  window.open('/frame-popup', '_blank');
  window.attempt.push('returned');
};
</script>"""


def page(title, secondary):
    return f"""<!doctype html><title>{title}</title>
<style>
body {{margin:0;background:#fff}}
#motion {{position:absolute;left:0;top:0;width:144px;height:80px;
animation:pulse 0.65s linear alternate infinite}}
@keyframes pulse {{from {{background:#f00000}} to {{background:#0000f0}}}}
#feedback {{position:absolute;left:160px;top:12px;width:50px;height:48px;background:rgb(30,45,60)}}
#popup,#link,#entry {{position:absolute;left:24px;width:240px;height:36px}}
#popup {{top:106px}} #link {{top:163px}} #entry {{top:220px}}
</style>
<div id="motion"></div>
<button id="feedback" aria-label="Capture feedback"></button>
<button id="popup">Attempt popup</button>
<a id="link" target="_blank" href="{secondary}/linked">Trusted anchor</a>
<input id="entry" aria-label="Trusted text">
<script>
window.addEventListener('pageshow', event => window.wasRestored = event.persisted);
window.autoAttempt = ['before'];
window.open('/automatic-popup','_blank');
window.autoAttempt.push('returned');
window.clicked = [0];
window.feedback = [];
window.inputTrusted = [];
document.querySelector('#popup').onclick = event => {{
  window.clicked = [window.clicked[0] + 1, event.isTrusted, navigator.userActivation.isActive];
  window.open('/clicked-popup','_blank');
  window.clicked.push('returned');
}};
document.querySelector('#feedback').onclick = event => {{
  window.feedback = [event.isTrusted, navigator.userActivation.isActive];
  event.currentTarget.style.background = 'rgb(15,160,55)';
}};
document.querySelector('#entry').addEventListener('input', event => window.inputTrusted.push(event.isTrusted));
</script>"""


class Fixtures:
    def __init__(self):
        self.hits = collections.Counter()
        self.lock = threading.Lock()

    def snapshot(self):
        with self.lock:
            return self.hits.copy()

    def endpoint(self, handler):
        path = urlsplit(handler.path).path
        host = handler.headers["Host"]
        with self.lock:
            self.hits[host, handler.path] += 1
        if path == "/service-worker.js":
            return "application/javascript", WORKER.replace("DOCUMENT", json.dumps(page("Worker document", self.secondary)))
        if path == "/worker-asset":
            return "text/plain", "network-asset"
        if path == "/dedicated.js":
            return "application/javascript", "postMessage('owned-dedicated-worker')"
        if path == "/linked":
            return "text/html", "<title>Second origin</title><h1>Same-page trusted link</h1>"
        if path == "/frame":
            return "text/html", FRAME
        if path in DENIED:
            return "text/html", "<title>Popup destination control</title>"
        if path == "/worker-page":
            return "text/html", "<title>Network fallback document</title>"
        return "text/html", page("Synthetic seed", self.secondary)

    @contextlib.contextmanager
    def server(self):
        fixtures = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, _format, *_args):
                pass

            def do_GET(self):
                mime, body = fixtures.endpoint(self)
                payload = body.encode()
                self.send_response(200)
                self.send_header("Content-Type", mime)
                self.send_header("Content-Length", str(len(payload)))
                self.send_header("Cache-Control", "no-store")
                self.end_headers()
                self.wfile.write(payload)

        with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler) as httpd:
            server = threading.Thread(target=httpd.serve_forever, daemon=True)
            server.start()
            try:
                yield httpd.server_port
            finally:
                httpd.shutdown()
                server.join(timeout=2)
