{
  const all = (query, root = document) => [...root.querySelectorAll(query)]
  const press = (buttons, chosen) => buttons.forEach((b) => b.setAttribute('aria-pressed', String(b === chosen)))

  // Copy beside a command.
  for (const button of all('.copy')) {
    button.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(button.parentElement.querySelector('code').textContent)
        button.textContent = 'Copied'
      } catch {
        getSelection().selectAllChildren(button.parentElement.querySelector('code'))
        button.textContent = 'Selected'
      }
      setTimeout(() => (button.textContent = 'Copy'), 2000)
    })
  }

  // The clip of the first screen. Its steps seek in it, and the wheel turns with them.
  const video = document.querySelector('.steer video')
  if (video) {
    const steps = all('.steps [data-at]')
    const play = document.querySelector('.steps .play')
    const wheel = document.querySelector('.steer .helm')
    let shown = 0
    const show = (n) => {
      if (n === shown) return
      shown = n
      press(steps, steps[n])
      wheel.style.rotate = `${n * 30}deg`
    }
    const now = () => steps.findLastIndex((s) => video.currentTime >= Number(s.dataset.at) - 0.05)
    video.addEventListener('timeupdate', () => show(Math.max(0, now())))
    steps.forEach((step, n) => step.addEventListener('click', () => {
      video.currentTime = Number(step.dataset.at)
      show(n)
    }))
    const say = () => (play.textContent = video.paused ? 'Play' : 'Pause')
    video.addEventListener('play', say)
    video.addEventListener('pause', say)
    play.addEventListener('click', () => (video.paused ? video.play().catch(say) : video.pause()))
    if (!matchMedia('(prefers-reduced-motion: reduce)').matches) video.play().catch(say)
  }

  // One session, as Chat or as Terminal.
  for (const group of all('[data-views]')) {
    const buttons = all('button', group)
    buttons.forEach((b) => b.addEventListener('click', () => {
      press(buttons, b)
      all(`#${group.dataset.views} img`).forEach((img) => (img.hidden = img.dataset.view !== b.dataset.view))
    }))
  }

  // The palettes of the app, by day and by night.
  const look = document.querySelector('#look')
  if (look) {
    const palettes = all('[data-palette]'), times = all('[data-time]')
    const chosen = (buttons) => buttons.find((b) => b.getAttribute('aria-pressed') === 'true')
    const change = (buttons, b) => {
      press(buttons, b)
      const palette = chosen(palettes), time = chosen(times)
      look.src = `img/look-${palette.dataset.palette}-${time.dataset.time}.webp`
      look.alt = `The home page in the palette ${palette.textContent.trim()}, ${time.dataset.time === 'light' ? 'by day' : 'by night'}`
    }
    for (const buttons of [palettes, times]) buttons.forEach((b) => b.addEventListener('click', () => change(buttons, b)))
  }

  // Which part of a guide is being read.
  const entries = all('.toc a')
  if (entries.length) {
    const spy = new IntersectionObserver((seen) => {
      for (const { isIntersecting, target } of seen) {
        if (isIntersecting) entries.forEach((a) => (a.hash === `#${target.id}` ? a.setAttribute('aria-current', 'true') : a.removeAttribute('aria-current')))
      }
    }, { rootMargin: '-15% 0px -75% 0px' })
    all('.guide article > section').forEach((section) => spy.observe(section))
  }
}
