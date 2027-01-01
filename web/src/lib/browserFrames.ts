export const browserFrameClass = 'block h-auto max-h-full w-auto max-w-full select-none'

function latestFrames(present: (frame: Blob, current: () => boolean) => Promise<void>) {
  let generation = 0
  let decoding = false
  let pending: Blob | undefined

  async function paint() {
    decoding = true
    try {
      while (pending) {
        const frame = pending
        pending = undefined
        const frameGeneration = generation
        await present(frame, () => frameGeneration === generation)
      }
    } finally {
      decoding = false
    }
  }

  return {
    push(data: Blob | ArrayBuffer) {
      // Keep the current image while decoding. If frames arrive faster than
      // they can be decoded, save only the newest waiting image.
      pending = data instanceof Blob ? data : new Blob([data], { type: 'image/jpeg' })
      if (!decoding) void paint()
    },
    clear() {
      generation++
      pending = undefined
    },
  }
}

export function browserFrames(canvas: HTMLCanvasElement | null) {
  const frames = latestFrames(async (frame, current) => {
    if (!canvas) return
    let bitmap: ImageBitmap
    try {
      bitmap = await createImageBitmap(frame)
    } catch {
      return
    }
    try {
      if (!current()) return
      const context = canvas.getContext('2d', { alpha: false })
      if (!context) return
      if (canvas.width !== bitmap.width) canvas.width = bitmap.width
      if (canvas.height !== bitmap.height) canvas.height = bitmap.height
      context.drawImage(bitmap, 0, 0)
    } finally {
      bitmap.close()
    }
  })
  return {
    ...frames,
    clear() {
      frames.clear()
      if (!canvas) return
      canvas.width = 0
      canvas.height = 0
    },
  }
}

function releaseImage(image: HTMLImageElement | undefined) {
  if (!image) return
  const source = image.getAttribute('src')
  if (!source) return
  image.removeAttribute('src')
  URL.revokeObjectURL(source)
}

export function browserImageFrames(host: HTMLDivElement | null) {
  let loading: HTMLImageElement | undefined
  let visible: HTMLImageElement | undefined
  const frames = latestFrames(async (frame, current) => {
    if (!host) return
    const image = new Image()
    image.alt = ''
    image.draggable = false
    image.className = browserFrameClass
    image.dataset.browserFrame = ''
    loading = image
    try {
      const jpeg = frame.type === 'image/jpeg' ? frame : new Blob([frame], { type: 'image/jpeg' })
      image.src = URL.createObjectURL(jpeg)
      await image.decode()
      if (!current() || !image.naturalWidth || !image.naturalHeight) return
      const previous = visible
      host.replaceChildren(image)
      visible = image
      releaseImage(previous)
    } catch {
      // Keep the displayed image when the next frame cannot be decoded.
    } finally {
      loading = undefined
      if (image !== visible) releaseImage(image)
    }
  })
  return {
    ...frames,
    clear() {
      frames.clear()
      releaseImage(loading)
      host?.replaceChildren()
      releaseImage(visible)
      visible = undefined
    },
  }
}
