"""Relay the only browser-namespace listener to the fixed fixture proxy."""
import ctypes
import errno
import http.client
import http.server
import json
import os
from pathlib import Path
import select
import signal
import socket
import socketserver
import subprocess
import sys
import threading

IP = "/usr/sbin/ip"


def relay(left, right):
    peers = {left: right, right: left}
    left.settimeout(7)
    right.settimeout(7)
    while peers:
        incoming, _, _ = select.select(list(peers), [], [], 7)
        if not incoming:
            return
        for src in incoming:
            dst = peers[src]
            chunk = src.recv(65536)
            if chunk:
                dst.sendall(chunk)
            else:
                dst.shutdown(socket.SHUT_WR)
                del peers[src]


def start_relay(server_type, address, outbound):
    class Handler(socketserver.BaseRequestHandler):
        def handle(self):
            with outbound() as peer:
                relay(self.request, peer)

    class Server(server_type):
        daemon_threads = True

        def handle_error(self, _request, _address):
            # Peer closure and the deliberately stopped proxy are normal controls.
            if not isinstance(sys.exc_info()[1], OSError):
                super().handle_error(_request, _address)

    return Server(address, Handler)


def prepare_network(outer_namespace, ports):
    assert os.readlink("/proc/self/ns/net") != outer_namespace
    subprocess.run([IP, "link", "set", "lo", "up"], check=True)
    links = subprocess.check_output([IP, "-json", "link", "show"], text=True)
    assert [link["ifname"] for link in json.loads(links)] == ["lo"]
    assert not subprocess.check_output([IP, "-4", "route", "show"])
    ipv6 = subprocess.check_output([IP, "-6", "route", "show"], text=True)
    assert all(route.startswith("::1 ") for route in ipv6.splitlines())
    for port in ports:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as client:
            client.settimeout(2)
            assert client.connect_ex(("127.0.0.1", port)) == errno.ECONNREFUSED, port
    print("POLICY NET direct TCP origin, denied-origin and TLS addresses refused in browser namespace",
          flush=True)


def connect_unix(path):
    client = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    try:
        client.connect(path)
    except OSError:
        client.close()
        raise
    return client


class Decoy(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        with self.server.hit_log.open('a') as log:
            print('hit', file=log)
        self.send_response(204)
        self.end_headers()

    def log_message(self, *_):
        pass


def serve_decoy_and_relay(parent, decoy, proxy):
    keep = {decoy.fileno(), proxy.fileno()}
    for entry in os.listdir('/proc/self/fd'):
        fd = int(entry)
        if fd not in keep:
            try:
                os.close(fd)
            except OSError as error:
                if error.errno != errno.EBADF:
                    raise
    libc = ctypes.CDLL(None, use_errno=True)
    pr_set_pdeathsig = 1
    if libc.prctl(pr_set_pdeathsig, signal.SIGKILL, 0, 0, 0) != 0 or os.getppid() != parent:
        os._exit(70)
    threading.Thread(target=decoy.serve_forever, daemon=True).start()
    proxy.serve_forever(poll_interval=0.1)


def exec_browser(proxy_path, proxy_port, outer_namespace, ports, command):
    prepare_network(outer_namespace, ports)
    origin_port = ports[0]
    with (start_relay(socketserver.ThreadingTCPServer, ('127.0.0.1', proxy_port),
                      lambda: connect_unix(proxy_path)) as proxy,
          http.server.ThreadingHTTPServer(('127.0.0.1', origin_port), Decoy) as decoy):
        decoy.hit_log = Path(proxy_path).with_name('decoy-hits')
        parent = os.getpid()
        if os.fork() == 0:
            try:
                serve_decoy_and_relay(parent, decoy, proxy)
            finally:
                os._exit(70)
        client = http.client.HTTPConnection('127.0.0.1', origin_port, timeout=3)
        try:
            client.request('GET', '/decoy-control')
            assert client.getresponse().status == 204
        finally:
            client.close()
        assert decoy.hit_log.read_text() == 'hit\n'
        print('POLICY NET direct same-address loopback decoy positive control reached', flush=True)
    os.execv(command[0], command)


if __name__ == "__main__":
    socket_path, proxy_port, namespace, ports, *command = sys.argv[1:]
    exec_browser(socket_path, int(proxy_port), namespace, [int(port) for port in ports.split(",")], command)
