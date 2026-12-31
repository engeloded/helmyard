export function browserFrames(canvas: HTMLCanvasElement | null) {
  let generation = 0
  let decoding = false
  let pending: Blob | undefined

  async function paint() {
    if (!canvas) return
    decoding = true
    try {
      while (pending) {
        const frame = pending
        pending = undefined
        const frameGeneration = generation
        let bitmap: ImageBitmap
        try {
          bitmap = await createImageBitmap(frame)
        } catch {
          // Preserve the displayed image if a frame cannot be decoded.
          continue
        }
        try {
          if (frameGeneration !== generation) continue
          const context = canvas.getContext('2d', { alpha: false })
          if (!context) continue
          if (canvas.width !== bitmap.width) canvas.width = bitmap.width
          if (canvas.height !== bitmap.height) canvas.height = bitmap.height
          context.drawImage(bitmap, 0, 0)
        } finally {
          bitmap.close()
        }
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
      if (!canvas) return
      canvas.width = 0
      canvas.height = 0
    },
  }
}
