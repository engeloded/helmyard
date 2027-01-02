import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as http from 'node:http'
import * as path from 'node:path'
import type { E2EState } from '../e2e/state'

const CHROMIUM = '/opt/chromium'
export const hasChromium = () => fs.existsSync(path.join(CHROMIUM, 'chrome'))

/** The offline Browser starts with fresh profiles and a copy of the pinned program files. */
export function prepareChromium(state: E2EState) {
  if (process.env.DEMO_SANDBOX !== '1') throw new Error('run this with web/demo/make-media.sh')
  const data = state.env.SESSIONBAY_DATA_DIR
  const version = cp.execFileSync(path.join(CHROMIUM, 'chrome'), ['--version'], { encoding: 'utf8' }).match(/\d+\.\d+\.\d+\.\d+/)?.[0]
  if (!version) throw new Error('Could not read the Chromium version')
  const runtime = path.join(data, 'browser/runtime')
  const generation = `release-${version}-demo`
  const release = path.join(runtime, generation)
  fs.mkdirSync(runtime, { recursive: true })
  fs.cpSync(CHROMIUM, release, { recursive: true })
  fs.copyFileSync(path.join(import.meta.dirname, '../../internal/browser/assets/devtools.tar.gz'), path.join(release, 'devtools.tar.gz'))
  fs.symlinkSync(generation, path.join(runtime, 'active'))
}

const escapeHTML = (text: string) => text.replace(/[&<>]/g, (char) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[char]!)

/** A labeled stand-in for the licensed editor, served through SessionBay's actual editor proxy. */
export async function startDemoEditor(state: E2EState, folder: string) {
  const editor = path.join(state.env.SESSIONBAY_DATA_DIR, 'editor')
  const socket = path.join(state.root, 'editor.sock')
  fs.mkdirSync(editor, { recursive: true })
  fs.writeFileSync(path.join(editor, 'installed.json'), JSON.stringify({ version: '1.0.0', socket }), { mode: 0o600 })
  const server = http.createServer((request, response) => {
    const url = new URL(request.url ?? '/', 'http://localhost')
    if (url.pathname !== '/vscode/' || url.searchParams.get('folder') !== folder) {
      response.writeHead(404).end()
      return
    }
    const source = fs.readFileSync(path.join(folder, 'site/hours.py'), 'utf8')
    // The colours that SessionBay gives the editor in its Bay theme by night.
    const colors = JSON.parse(fs.readFileSync(path.join(import.meta.dirname, '../../internal/api/editor_colors.json'), 'utf8')).bay.dark as Record<string, string>
    const color = (name: string) => colors[name]
    const lines = source.trimEnd().split('\n').map((line, index) =>
      `<span><i>${index + 1}</i>${escapeHTML(line)}</span>`).join('')
    response.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
    response.end(`<!doctype html><html lang="en"><meta charset="utf-8"><title>Sample editor</title>
    <style>
      *{box-sizing:border-box}body{margin:0;color:${color('foreground')};background:${color('editor.background')};font:14px/1.6 system-ui}
      header{display:flex;justify-content:space-between;gap:12px;background:${color('titleBar.activeBackground')};padding:12px 16px;color:${color('titleBar.activeForeground')};border-bottom:1px solid ${color('titleBar.border')}}
      main{display:grid;grid-template-columns:minmax(100px,22%) minmax(0,1fr);min-height:calc(100vh - 48px)}
      aside{background:${color('sideBar.background')};border-right:1px solid ${color('sideBar.border')};padding:18px 10px}aside p{margin:8px 0}aside .file{background:${color('list.activeSelectionBackground')};padding:4px 8px}
      h1{font:600 14px ui-monospace,monospace;margin:0;background:${color('editorGroupHeader.tabsBackground')};color:${color('tab.activeForeground')};padding:12px 16px}
      pre{margin:0;padding:18px 10px;overflow:auto;color:${color('editor.foreground')}}pre span{display:block}i{display:inline-block;width:32px;color:${color('editorLineNumber.foreground')};font-style:normal}
    </style>
    <header><strong>Sample editor</strong><span>Stand-in for VS Code</span></header>
    <main><aside><strong>bakery-orders</strong><p>site</p><p class="file">hours.py</p></aside>
    <section><h1>site/hours.py</h1><pre>${lines}</pre></section></main></html>`)
  })
  await new Promise<void>((resolve, reject) => server.once('error', reject).listen(socket, resolve))
  return () => server.close()
}

/** A small development site for the synthetic bakery project, reached only through sandbox loopback. */
export async function startBakeryPreview() {
  const server = http.createServer((_, response) => {
    response.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
    response.end(`<!doctype html><html lang="en"><meta charset="utf-8"><title>Juniper Bakery</title>
    <style>
      *{box-sizing:border-box}body{margin:0;background:#f5ecdd;color:#392a22;font:17px/1.5 system-ui}
      header{background:#392a22;color:#fff4df;padding:14px 28px;font-weight:700}main{max-width:640px;margin:auto;padding:6vw 28px}
      h1{font:600 clamp(38px,6vw,76px)/1 Georgia,serif;margin:0 0 16px}h2{font:600 26px Georgia,serif;margin-top:24px}
      p{margin:0 0 16px}.hours{background:#fff9ed;border:1px solid #cfbda5;border-radius:12px;padding:18px 22px}
      .hours p{margin:0;display:flex;justify-content:space-between;gap:8px}.hours p+p{border-top:1px solid #ecdcca;margin-top:10px;padding-top:10px}
      .open{color:#275b39;font-weight:700}
    </style>
    <header>Juniper Bakery</header><main><h1>Fresh from the oven</h1>
    <p>Sourdough, morning buns, and coffee on Hawthorn Lane.</p>
    <h2>Holiday opening hours</h2><div class="hours"><p><strong>Friday</strong><span class="open">Open until 16:00</span></p>
    <p><strong>Saturday</strong><span>08:00 – 14:00</span></p><p><strong>Sunday</strong><span>Closed</span></p></div></main></html>`)
  })
  await new Promise<void>((resolve, reject) => server.once('error', reject).listen(0, '127.0.0.1', resolve))
  const address = server.address()
  if (!address || typeof address === 'string') throw new Error('Could not start the demo development server')
  return { url: `http://127.0.0.1:${address.port}/`, close: () => server.close() }
}
