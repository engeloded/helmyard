import { once } from 'node:events'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'

export const bandHeight = 96
export const initialGreen = 57
export const finalGreen = 104
const bandCount = 40
const functionalViews = ['first', 'second', 'final'] as const
export type FunctionalView = typeof functionalViews[number]

export async function startScrollSite() {
  let churnReport: Record<string, string> | undefined
  const viewports = new Map<string, {
    documentStartedAt: number
    revision: number
    size?: { width: number; height: number }
  }>()
  const scrollEnds = new Map<string, { position: number; count: number; time: number; peak?: number }>()
  let delayed: (() => void) | undefined
  const finishNavigation = () => {
    delayed?.()
    delayed = undefined
  }
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? '/', 'http://localhost')
    if (url.pathname === '/viewport') {
      const view = url.searchParams.get('view') ?? ''
      const documentStartedAt = Number(url.searchParams.get('document'))
      const revision = Number(url.searchParams.get('revision'))
      // Requests from successive resize events can arrive in a different order.
      const previous = viewports.get(view)
      const newer = !previous || documentStartedAt > previous.documentStartedAt ||
        (previous.size && documentStartedAt === previous.documentStartedAt && revision > previous.revision)
      if (newer && documentStartedAt > 0 && Number.isFinite(documentStartedAt) && Number.isInteger(revision) && revision > 0) {
        viewports.set(view, {
          documentStartedAt, revision,
          size: { width: Number(url.searchParams.get('width')), height: Number(url.searchParams.get('height')) },
        })
      }
      return response.writeHead(204).end()
    }
    if (url.pathname === '/scroll-end') {
      const view = url.searchParams.get('view') ?? ''
      const time = Number(url.searchParams.get('time'))
      const peak = url.searchParams.get('peak')
      if (time > (scrollEnds.get(view)?.time ?? 0)) {
        scrollEnds.set(view, {
          position: Number(url.searchParams.get('position')),
          count: Number(url.searchParams.get('count')),
          time, ...(peak === null ? {} : { peak: Number(peak) }),
        })
      }
      return response.writeHead(204).end()
    }
    if (url.pathname === '/churned') {
      churnReport = Object.fromEntries(url.searchParams)
      return response.writeHead(204).end()
    }
    const green = url.pathname === '/final' ? finalGreen : initialGreen
    const burst = url.searchParams.get('frames') === '180' || url.searchParams.get('workload') === 'iframe-burst'
    const batched = url.searchParams.get('workload') === 'iframe-churn'
    const bands = Array.from({ length: bandCount }, (_, i) =>
      `<div style="height:${bandHeight}px;background:rgb(${24 + i * 5},${green},180)">Band ${i}</div>`).join('')
    response.setHeader('Content-Type', 'text/html')
    const script = burst || batched ? frameWorkload(batched ? 4 : 180) : ''
    const view = url.searchParams.get('view') === 'streamed' ? 'streamed' : 'direct'
    const functionalView = functionalViews.find((view) => view === url.searchParams.get('view'))
    const content = url.pathname === '/measure'
      ? scrollArticle(url.searchParams.get('workload') === 'ordinary' ? 48 : 24) + viewportReporter(view, burst)
      : bands + (functionalView ? viewportReporter(functionalView) : '')
    const body = `<!doctype html><title>Scroll fixture</title><body style="margin:0">${content}${script}`
    if (url.pathname === '/slow') delayed = () => { response.end(body) }
    else response.end(body)
  })
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  const { port } = server.address() as AddressInfo
  return {
    origin: `http://127.0.0.1:${port}`,
    viewport: (view: string) => viewports.get(view)?.size,
    scrollEnd: (view: string) => scrollEnds.get(view),
    resetScrollEnds: () => { scrollEnds.clear() },
    resetViewport: (view: string) => {
      const previous = viewports.get(view)
      if (previous) viewports.set(view, { documentStartedAt: previous.documentStartedAt, revision: previous.revision })
    },
    churned: () => churnReport !== undefined,
    churnReport: () => churnReport,
    resetChurn: () => { churnReport = undefined },
    waiting: () => !!delayed,
    finishNavigation,
    close: () => {
      finishNavigation()
      return new Promise<void>((done, reject) => server.close((error) => error ? reject(error) : done()))
    },
  }
}

// Each row identifies its vertical position through dark and light cells. The same
// pattern is read from the compositor output in direct and SessionBay measurements.
function scrollRuler() {
  return Array.from({ length: 384 }, (_, index) => {
    const bits = Array.from({ length: 10 }, (_, bit) =>
      `<i style="width:16px;background:${(index + 512) & (1 << bit) ? '#eee' : '#111'}"></i>`).join('')
    return `<div style="display:flex;height:12px">${bits}</div>`
  }).join('')
}

function scrollArticle(cardCount: number) {
  const subjects = ['First observations', 'Sketching a route', 'Reading the map', 'Checking the landmarks']
  const cards = Array.from({ length: cardCount }, (_, i) => `
    <article>
      <div class="illustration" style="--hue:${i * 53 % 360}"></div>
      <section><h2>${subjects[i % subjects.length]}</h2>
        <p>The field notes follow paths near the shore, with junctions marked on the printed guide.
        The route starts beside the old station and turns inland beyond the footbridge.</p></section>
    </article>`).join('')
  return `<style>
    body { color:#183146; background:#eff4f6; font:15px system-ui,sans-serif }
    aside { position:absolute; inset:0 auto auto 0; width:160px }
    main { margin-left:177px; padding:16px 12px 16px 0 }
    h1 { font-size:26px; margin:0 0 16px }
    h2 { font-size:17px; margin:0 }
    p { line-height:1.45; margin:8px 0 0 }
    article { display:grid; grid-template-columns:minmax(70px, 28%) auto; gap:12px; margin-bottom:12px;
      padding:11px; background:white; border:1px solid #d9e4e9; border-radius:8px; }
    .illustration { border-radius:5px; background:
      repeating-linear-gradient(115deg, transparent 0 7px, #ffffff30 8px 9px),
      radial-gradient(circle at 28% 35%, hsl(var(--hue) 82% 76%) 0 16%, transparent 18%),
      linear-gradient(145deg, hsl(var(--hue) 62% 31%), hsl(var(--hue) 58% 63%) 65%, #eaffe9); }
    </style><aside aria-hidden="true">${scrollRuler()}</aside><main><h1>Notes from the coastal route</h1>${cards}</main>`
}

function frameWorkload(batchSize: number) {
  return `<script>
    addEventListener('scroll', () => {
      const start = performance.now();
      const onset = performance.timeOrigin + start;
      const visibility = document.visibilityState;
      const focused = document.hasFocus();
      let frames = 0;
      let batches = 0;
      let appendMs = 0;
      const appendBatch = () => {
        const batchStart = performance.now();
        const end = Math.min(frames + ${batchSize}, 180);
        for (; frames < end; frames++) {
          const frame = document.createElement('iframe');
          frame.srcdoc = '<p>Frame fixture</p>';
          document.body.append(frame);
        }
        appendMs += performance.now() - batchStart;
        batches++;
        if (frames < 180) {
          requestAnimationFrame(appendBatch);
          return;
        }
        const finished = performance.timeOrigin + performance.now();
        requestAnimationFrame(() => {
          const report = new URLSearchParams({
            onset, finished, frames, batches, appendMs, nextFrameMs: performance.now() - start, visibility, focused,
            width: innerWidth, height: innerHeight,
          });
          fetch('/churned?' + report);
        });
      };
      appendBatch();
    }, { once: true });
  </script>`
}

function viewportReporter(view: 'streamed' | 'direct' | FunctionalView, trackPeak = false) {
  return `<script>
    let viewportRevision = 0;
    const reportViewport = () => fetch('/viewport?' + new URLSearchParams({
      view: '${view}', width: innerWidth, height: innerHeight,
      document: performance.timeOrigin, revision: ++viewportRevision,
    }));
    addEventListener('resize', reportViewport);
    reportViewport();
  </script>${scrollEndReporter(view, trackPeak)}`
}

function scrollEndReporter(view: 'streamed' | 'direct' | FunctionalView, trackPeak: boolean) {
  const observePeak = trackPeak ? `
    let peak = 0;
    addEventListener('scroll', () => { peak = Math.max(peak, scrollY); }, { passive: true });` : ''
  return `<script>${observePeak}
    let scrollEndCount = 0;
    let sendScrollEnd;
    addEventListener('scrollend', () => {
      const report = new URLSearchParams({
        view: '${view}', position: scrollY, count: ++scrollEndCount,
        time: performance.timeOrigin + performance.now(),
        ${trackPeak ? 'peak: Math.max(peak, scrollY),' : ''}
      });
      clearTimeout(sendScrollEnd);
      sendScrollEnd = setTimeout(() => fetch('/scroll-end?' + report), 40);
    });
  </script>`
}
