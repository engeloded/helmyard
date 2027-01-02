{
  const all = (query, root = document) => [...root.querySelectorAll(query)]
  const press = (buttons, chosen) => buttons.forEach((b) => b.setAttribute('aria-pressed', String(b === chosen)))
  const root = document.documentElement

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

  // The season and the time of day of the page, remembered in this browser. Without a choice the system says
  // whether it is night.
  const dark = matchMedia('(prefers-color-scheme: dark)')
  const look = document.querySelector('#look')
  const small = matchMedia('(max-width: 560px)')
  const names = { bay: 'Bay', fern: 'Fern, in spring', lagoon: 'Lagoon, in summer', lichen: 'Lichen, in autumn', iris: 'Iris, in winter' }
  const paint = () => {
    const palette = names[root.dataset.palette] ? root.dataset.palette : 'bay'
    const night = root.dataset.time ? root.dataset.time === 'night' : dark.matches
    for (const b of all('[data-palette-choice]')) b.setAttribute('aria-pressed', String(b.dataset.paletteChoice === palette))
    for (const b of all('[data-time-choice]')) b.setAttribute('aria-pressed', String((b.dataset.timeChoice === 'night') === night))
    const ground = getComputedStyle(root).backgroundColor
    for (const meta of all('meta[name=theme-color]')) meta.content = ground
    if (!look) return
    for (const source of all('source', look.parentElement)) source.remove()
    look.width = small.matches ? 780 : 1000
    look.height = small.matches ? 1520 : 640
    look.src = `img/look-${small.matches ? 'phone-' : ''}${palette}-${night ? 'dark' : 'light'}.webp`
    look.alt = `Overview in the theme ${names[palette]}, ${night ? 'by night' : 'by day'}`
  }
  const choose = (name, key, value) => {
    root.dataset[name] = value
    try {
      localStorage.setItem(key, value)
    } catch {
      /* not remembered */
    }
    paint()
  }
  for (const b of all('[data-palette-choice]')) b.addEventListener('click', () => choose('palette', 'sitePalette', b.dataset.paletteChoice))
  for (const b of all('[data-time-choice]')) b.addEventListener('click', () => choose('time', 'siteTime', b.dataset.timeChoice))
  for (const themes of all('.themes')) themes.hidden = false
  for (const media of [dark, small]) media.addEventListener('change', paint)
  paint()

  // The ship's wheel tells the visitor's time.
  const hour = document.querySelector('.clock')
  if (hour) {
    const tick = () => {
      const now = new Date()
      hour.querySelector('time').textContent = now.toLocaleTimeString('en', { hour: 'numeric', minute: '2-digit' })
      hour.querySelector('span').textContent = now.toLocaleDateString('en', { weekday: 'long', month: 'long', day: 'numeric' })
      hour.querySelector('[data-hand=hour]').setAttribute('transform', `rotate(${(now.getHours() % 12) * 30 + now.getMinutes() / 2})`)
      hour.querySelector('[data-hand=minute]').setAttribute('transform', `rotate(${now.getMinutes() * 6})`)
      setTimeout(tick, 60_000 - (Date.now() % 60_000))
    }
    tick()
    hour.style.visibility = 'visible'
  }

  // The sessions of the first screen. Once nothing waits for an answer, the lighthouse goes dark.
  const berths = document.querySelector('.berths')
  if (berths) {
    const told = document.querySelector('.told p')
    const again = document.querySelector('.again')
    const beam = document.querySelector('.hero .beam')
    const asking = all('.ask', berths).map((row) => ({ row, state: row.querySelector('.state'), says: row.querySelector('p'), button: row.querySelector('button'), before: [row.querySelector('.state').textContent, row.querySelector('p').textContent] }))
    const first = told.textContent
    const show = () => {
      const open = asking.filter(({ row }) => row.classList.contains('ask')).length
      beam.classList.toggle('out', open === 0)
      again.hidden = open === asking.length
      told.textContent = open === asking.length ? first : open ? 'One still waits, so the light stays on.' : 'Nothing waits for you, so the light is out.'
    }
    const set = (one, waits) => {
      one.row.classList.toggle('ask', waits)
      one.row.classList.toggle('run', !waits)
      one.state.textContent = waits ? one.before[0] : 'Running'
      one.says.textContent = waits ? one.before[1] : one.button.dataset.then
      one.button.hidden = !waits
      document.querySelector(`.hero [data-light="${one.row.dataset.boat}"]`).classList.toggle('on', !waits)
      show()
    }
    for (const one of asking) {
      one.button.hidden = false
      one.button.addEventListener('click', () => {
        set(one, false)
        // The focus goes on to what is left to press.
        ;(asking.find(({ row }) => row.classList.contains('ask'))?.button ?? again).focus()
      })
    }
    again.addEventListener('click', () => {
      asking.forEach((one) => set(one, true))
      asking[0].button.focus()
    })
    document.querySelector('.told').hidden = false
  }

  // The clip of a phone. Its steps seek in it. It plays only while it is in sight.
  const video = document.querySelector('.clip video')
  if (video) {
    video.controls = false
    const steps = all('.steps [data-at]')
    const play = document.querySelector('.steps .play')
    const now = () => steps.findLastIndex((s) => video.currentTime >= Number(s.dataset.at) - 0.05)
    video.addEventListener('timeupdate', () => press(steps, steps[Math.max(0, now())]))
    steps.forEach((step) => step.addEventListener('click', () => {
      video.currentTime = Number(step.dataset.at)
      press(steps, step)
    }))
    const say = () => (play.textContent = video.paused ? 'Play' : 'Pause')
    let stopped = matchMedia('(prefers-reduced-motion: reduce)').matches
    video.addEventListener('play', say)
    video.addEventListener('pause', say)
    play.addEventListener('click', () => {
      stopped = !video.paused
      if (stopped) video.pause()
      else video.play().catch(say)
    })
    new IntersectionObserver(([{ isIntersecting }]) => {
      if (!isIntersecting) video.pause()
      else if (!stopped) video.play().catch(say)
    }, { threshold: 0.4 }).observe(video)
    document.querySelector('.steps').hidden = false
  }

  // One session, as Chat or as Terminal.
  for (const group of all('[data-views]')) {
    const buttons = all('button', group)
    buttons.forEach((b) => b.addEventListener('click', () => {
      press(buttons, b)
      all(`#${group.dataset.views} img`).forEach((img) => (img.hidden = img.dataset.view !== b.dataset.view))
    }))
    group.hidden = false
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
