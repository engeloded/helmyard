export type ViewerCommand = { kind: 'frame' } | { kind: 'click'; x: number; y: number } | { kind: 'key'; key: string }

declare global {
  interface Window {
    splitBrowser: (command: ViewerCommand) => Promise<{ jpeg?: string | null }>
  }
}

// Serialized into the existing same-origin Helmyard Browser pane by Playwright.
export function mountViewer(section: Element) {
  const request = (command: ViewerCommand) => window.splitBrowser(command)
  const canvas = document.createElement('canvas')
  canvas.id = 'native-fixture-viewer'
  canvas.width = 480
  canvas.height = 300
  canvas.tabIndex = 0
  canvas.setAttribute('aria-label', 'Native Chromium pixels')
  canvas.style.width = 'min(432px, 100%)'
  canvas.style.aspectRatio = '8 / 5'
  section.append(canvas)
  const drawing = canvas.getContext('2d', { willReadFrequently: true })!
  const fail = (error: unknown) => { canvas.dataset.error = String(error) }
  canvas.addEventListener('click', (event) => {
    if (!event.isTrusted) return
    const box = canvas.getBoundingClientRect()
    const x = (event.clientX - box.x) * canvas.width / box.width
    const y = (event.clientY - box.y) * canvas.height / box.height
    canvas.focus()
    void request({ kind: 'click', x, y }).catch(fail)
  })
  canvas.addEventListener('keydown', (event) => {
    if (!event.isTrusted || event.key.length !== 1) return
    event.preventDefault()
    void request({ kind: 'key', key: event.key }).catch(fail)
  })
  const colors = new Set<string>()
  async function draw() {
    while (canvas.isConnected) {
      await new Promise(requestAnimationFrame)
      if (!canvas.isConnected) return
      const { jpeg } = await request({ kind: 'frame' })
      if (!canvas.isConnected) return
      canvas.dataset.frameIdle = String(jpeg === null)
      if (jpeg === null) continue
      if (typeof jpeg !== 'string') throw new Error('Missing native frame payload')
      const frame = new Image()
      frame.src = `data:image/jpeg;base64,${jpeg}`
      await frame.decode()
      if (frame.naturalWidth !== canvas.width || frame.naturalHeight !== canvas.height) {
        throw new Error(`Unexpected frame size ${frame.naturalWidth}x${frame.naturalHeight}`)
      }
      drawing.drawImage(frame, 0, 0)
      const motion = drawing.getImageData(32, 32, 1, 1).data
      if (colors.size < 5) colors.add(`${motion[0]},${motion[2]}`)
      canvas.dataset.motionColors = String(colors.size)
      const [r, g, b] = drawing.getImageData(276, 36, 1, 1).data
      canvas.dataset.sample = b > 170 && g < 130 ? 'blue' : g > 150 && b < 140 && r < 80 ? 'green' : 'other'
    }
  }
  void draw().catch(fail)
}
