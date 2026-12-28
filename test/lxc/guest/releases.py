"""The releases page of GitHub on 127.0.0.1:8000, from /opt/test/releases. The file "latest" names the newest."""
import glob
import http.server

ROOT = "/opt/test/releases"


def pages():
    """What there is: the file, or the page that it leads to, by address. Nothing of a request gets into a path or a header."""
    with open(f"{ROOT}/latest", encoding="utf-8") as file:
        latest = file.read().strip()
    files, leads = {}, {"/releases/latest": f"/releases/tag/v{latest}"}
    for one in glob.glob(f"{ROOT}/*/*"):
        version, name = one.split("/")[-2:]
        files[f"/releases/download/v{version}/{name}"] = one
        if version == latest:
            leads[f"/releases/latest/download/{name}"] = f"/releases/download/v{version}/{name}"
    return files, leads


class Page(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_GET(self):
        files, leads = pages()
        if self.path in leads:
            self.send_response(302)
            self.send_header("Location", leads[self.path])
            self.send_header("Content-Length", "0")
            self.end_headers()
        elif self.path in files:
            with open(files[self.path], "rb") as file:
                raw = file.read()
            self.send_response(200)
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)
        else:
            self.send_error(404)


http.server.ThreadingHTTPServer(("127.0.0.1", 8000), Page).serve_forever()
