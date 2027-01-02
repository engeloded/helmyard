"""A Git server on this computer that speaks real https, with logins, and does wrong what a test wants."""

from __future__ import annotations

import base64
import http.server
import os
import ssl
import subprocess
import threading
from pathlib import Path

#: Made up. Nothing but these tests knows them.
OWNER, READER = ("owner", "made-up-1"), ("reader", "made-up-2")


class HttpsGit:
    """Serves the repositories in *root*. GIT_SSL_CAINFO names the certificate."""

    def __init__(self, root: Path, folder: Path) -> None:
        self.root, self.folder = root, folder
        #: Whether anybody can read, and how many pushes are taken without a word of it.
        self.public, self.loses = False, 0
        #: Repositories whose address only leads on to another one: {"/old.git": "/new.git"}.
        self.leads_on: dict[str, str] = {}
        #: Who asked for what, and the answer: ("reader", "GET", "git-upload-pack", 200).
        self.asked: list[tuple[str | None, str, str, int]] = []
        self.certificate, self._key = folder / "server.pem", folder / "server.key"
        subprocess.run(
            ["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2", "-subj", "/CN=localhost",
             "-addext", "subjectAltName=DNS:localhost", "-keyout", str(self._key), "-out", str(self.certificate)],
            check=True, capture_output=True, cwd=folder,
        )
        self.port = 0
        self.start()

    def start(self) -> None:
        outer = self

        class Handler(_Handler):
            server_of = outer

        self._server = http.server.ThreadingHTTPServer(("127.0.0.1", self.port), Handler)
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.minimum_version = ssl.TLSVersion.TLSv1_2
        context.load_cert_chain(self.certificate, self._key)
        self._server.socket = context.wrap_socket(self._server.socket, server_side=True, do_handshake_on_connect=False)
        self.port = self._server.server_port
        self._thread = threading.Thread(target=self._server.serve_forever, kwargs={"poll_interval": 0.02}, daemon=True)
        self._thread.start()

    def stop(self) -> None:
        self._server.shutdown()
        self._server.server_close()
        self._thread.join()

    def address(self, name: str) -> str:
        return f"https://localhost:{self.port}/{name}"


class _Handler(http.server.BaseHTTPRequestHandler):
    server_of: HttpsGit

    def log_message(self, *_args) -> None:
        pass

    def do_GET(self) -> None:
        self._serve(b"")

    def do_POST(self) -> None:
        if self.headers.get("Transfer-Encoding") == "chunked":
            body = b""
            while size := int(self.rfile.readline(), 16):
                body += self.rfile.read(size)
                self.rfile.readline()
            self.rfile.readline()
        else:
            body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self._serve(body)

    def _user(self) -> str | None:
        """"" without a login, None for a wrong one."""
        given = self.headers.get("Authorization", "")
        if not given:
            return ""
        pair = tuple(base64.b64decode(given.removeprefix("Basic ")).decode().split(":", 1))
        return pair[0] if pair in (OWNER, READER) else None

    def _answer(self, code: int, *headers: tuple[str, str], body: bytes = b"") -> None:
        service = next((one for one in ("git-upload-pack", "git-receive-pack") if one in self.path), "")
        self.server_of.asked.append((self._user(), self.command, service, code))
        self.send_response(code)
        for header in headers:
            self.send_header(*header)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _serve(self, body: bytes) -> None:
        server, user = self.server_of, self._user()
        path, _mark, query = self.path.partition("?")
        writes = "git-receive-pack" in self.path
        for old, new in server.leads_on.items():
            if path.startswith(f"{old}/"):
                return self._answer(301, ("Location", f"https://localhost:{server.port}{self.path.replace(old, new, 1)}"))
        if user is None or not user and (writes or not server.public):
            return self._answer(401, ("WWW-Authenticate", 'Basic realm="Git"'))
        if writes and user != OWNER[0]:
            return self._answer(403)
        done = subprocess.run(["git", "http-backend"], input=body, capture_output=True, cwd=server.root, env={
            "PATH": os.environ["PATH"], "HOME": str(server.folder), "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_PROJECT_ROOT": str(server.root), "GIT_HTTP_EXPORT_ALL": "1", "REQUEST_METHOD": self.command,
            "PATH_INFO": path, "QUERY_STRING": query, "CONTENT_TYPE": self.headers.get("Content-Type", ""),
            "CONTENT_LENGTH": str(len(body)), "HTTP_CONTENT_ENCODING": self.headers.get("Content-Encoding", ""),
            "GIT_PROTOCOL": self.headers.get("Git-Protocol", ""), "REMOTE_USER": user, "REMOTE_ADDR": "127.0.0.1",
        })
        if writes and self.command == "POST" and server.loses:
            server.loses -= 1
            self.close_connection = True
            return self.connection.close()
        head, _line, rest = done.stdout.partition(b"\r\n\r\n")
        headers = [tuple(line.split(": ", 1)) for line in head.decode().split("\r\n") if line]
        code = next((int(value.split()[0]) for name, value in headers if name == "Status"), 200)
        self._answer(code, *(pair for pair in headers if pair[0] != "Status"), body=rest)
        return None
