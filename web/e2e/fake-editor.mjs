// A stand-in for VS Code on a Unix socket, for editor.e2e.spec.ts: node fake-editor.mjs SOCKET.
// Its page shows what the editor was sent and keeps a WebSocket open. Each request's headers go
// to stdout, one JSON line each.
import * as crypto from 'node:crypto'
import * as http from 'node:http'

const html = (url) => `<!DOCTYPE html><html><meta charset="utf-8"><title>fake editor</title>
<h1>Fake editor</h1><p id="url">${url.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`)}</p><p id="socket">connecting</p>
<script>
const say = (text) => { document.getElementById('socket').textContent = text }
// Chromium can drop a socket that a frame opens in its first moments, before any request leaves
// it. VS Code connects again then, so the stand-in does too.
const connect = (left) => {
  const socket = new WebSocket(location.origin.replace('http', 'ws') + '/vscode/ws')
  let opened = false
  socket.onopen = () => { opened = true; say('open') }
  socket.onclose = () => opened || !left ? say('closed') : setTimeout(connect, 100, left - 1)
}
connect(5)
</script></html>`

const note = (request) => console.log(JSON.stringify({ method: request.method, url: request.url, headers: request.headers }))

const server = http.createServer((request, response) => {
  note(request)
  response.statusCode = Number(process.argv[3] || 200)
  response.setHeader('Content-Type', 'text/html; charset=utf-8')
  response.end(html(request.url))
})

server.on('upgrade', (request, socket) => {
  note(request)
  const accept = crypto.createHash('sha1').update(request.headers['sec-websocket-key'] + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11').digest('base64')
  socket.write(`HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`)
  socket.on('error', () => {})
  socket.on('data', () => {})
  socket.on('end', () => socket.end())
})

server.listen(process.argv[2], () => console.log('ready'))
