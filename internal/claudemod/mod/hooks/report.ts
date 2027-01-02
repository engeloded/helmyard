// Tells SessionBay which model, effort and permission mode this Claude has, when it starts and after
// each change. It only looks: every hook hands on what it was given, so nothing is added to the
// conversation, drawn or decided here. An answer that does not come is asked for again, in silence.
import type { EngineInterface, Register } from 'claude-code'
import type { Place } from '../types'

/** What a person chose: `asked` is a name such as "opus", null for the default. `model` is what that
 *  stands for. `at` is when, in case it is told late. */
interface Choice {
  asked: string | null
  model: string
  at: number
}

interface Effort {
  level: string
  at: number
}

/** What SessionBay does not have yet. Once it has it, a later report must not say it again: the person
 *  can have chosen something else since, in a way that nothing tells here. */
interface News {
  began?: string
  choice?: Choice
  effort?: Effort
}

const FIRST_WAIT_MS = 1000
const LONGEST_WAIT_MS = 15_000
const TIMEOUT_MS = 5000
// SessionBay can be a moment behind: it is still starting the session, or has yet to see that the
// person went to another conversation.
const TOO_EARLY = 409
const MAX_TOO_EARLY = 20
// SessionBay goes by what it was told for as long as it hears from here. Its reader allows for two
// that did not come.
const STILL_HERE_MS = 30_000

// Where to report. Claude drops its copy, the state, with a conversation that is left by /clear, and
// this one when it reads the file again.
let held: Place | undefined
let news: News = {}
// The model that answers. Claude can take another one by itself, as in plan mode.
let running: string | undefined
let lastEffort: string | undefined
// The end of a turn tells of the model that it began with, which is not the one chosen meanwhile.
let hasSwitchedInTurn = false
let changes = 0
let isSending = false
let tooEarly = 0

const isMaker = (url: string) => /^https:\/\/(?:[^/]+\.)?anthropic\.com(?::\d+)?(?:\/|$)/i.test(url)

/** Reports that the models are not those that Claude has by itself: another service has them, or the
 *  configuration says what their names stand for. */
async function hasOwnModels($: EngineInterface): Promise<boolean> {
  const url = await $.env.get('ANTHROPIC_BASE_URL')
  if (url && !isMaker(url)) return true
  return [
    await $.env.get('ANTHROPIC_DEFAULT_OPUS_MODEL'), await $.env.get('ANTHROPIC_DEFAULT_SONNET_MODEL'),
    await $.env.get('ANTHROPIC_DEFAULT_HAIKU_MODEL'), await $.env.get('ANTHROPIC_DEFAULT_FABLE_MODEL'),
    await $.env.get('CLAUDE_CODE_USE_BEDROCK'), await $.env.get('CLAUDE_CODE_USE_VERTEX'),
    await $.env.get('CLAUDE_CODE_USE_FOUNDRY'), await $.env.get('CLAUDE_CODE_USE_ANTHROPIC_AWS'),
  ].some(Boolean)
}

/** What no choice of a model stands for. "opusplan" is two models, so its name is kept. */
async function modelAtStart($: EngineInterface, running: string): Promise<string> {
  const named = (await $.env.get('ANTHROPIC_MODEL')) || (await $.settings.read({ key: 'model' }))
  return typeof named === 'string' && /^opusplan(\[1m\])?$/.test(named) ? named : running
}

/** The commands that Claude runs have no business with the secret, so it leaves the environment that
 *  they get. */
async function takePlace($: EngineInterface): Promise<void> {
  const url = await $.env.get('SESSIONBAY_REPORT_URL')
  const secret = await $.env.get('SESSIONBAY_REPORT_SECRET')
  const run = await $.env.get('SESSIONBAY_RUN_ID')
  if (url && secret && run) held = { url, secret, run }
  await place($)
  await $.env.set('SESSIONBAY_REPORT_SECRET', undefined)
}

/** Each of the two copies is made again from the other. */
async function place($: EngineInterface): Promise<Place | undefined> {
  const { value } = await $.state.get({ plugin: 'sessionbay', key: 'place' })
  if (held && !value) await $.state.set({ plugin: 'sessionbay', key: 'place' }, held)
  held ??= value
  return held
}

/** A Claude that starts itself again, as /tui does, has the environment that this one leaves. */
async function leavePlace($: EngineInterface): Promise<void> {
  const to = await place($)
  if (to) await $.env.set('SESSIONBAY_REPORT_SECRET', to.secret)
}

/** The secret of the session is for this computer only, so nothing is sent by way of a proxy. */
async function goesByProxy($: EngineInterface, url: string): Promise<boolean> {
  const proxies = [
    await $.env.get('HTTP_PROXY'), await $.env.get('http_proxy'),
    await $.env.get('HTTPS_PROXY'), await $.env.get('https_proxy'),
    await $.env.get('ALL_PROXY'), await $.env.get('all_proxy'),
  ]
  if (!proxies.some(Boolean)) return false
  const host = /^http:\/\/([^/]+?)(?::\d+)?(?:\/|$)/.exec(url)?.[1]
  // A program that knows both spellings can go by either, so each that is set has to leave it out.
  const direct = [await $.env.get('NO_PROXY'), await $.env.get('no_proxy')].filter(Boolean)
  const leavesOut = (list: string | undefined) => (list ?? '').split(/[\s,]+/).some(entry => entry === '*' || entry === host)
  return direct.length === 0 || !direct.every(leavesOut)
}

/** send reports whether it is settled: taken, or refused for good. */
async function send($: EngineInterface, told: News): Promise<boolean> {
  const to = await place($)
  if (!to || (await goesByProxy($, to.url))) return true
  running ??= await $.session.model() // after a reload of this file
  const { value: mode } = await $.state.get({ plugin: 'engine', key: 'mode' })
  const elsewhere = await hasOwnModels($)
  const { status } = await $.http.fetch(to.url, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-sessionbay-report': to.secret },
    body: JSON.stringify({ run: to.run, conversation: await $.session.id(), model: running, mode, elsewhere, ...told }),
    timeoutMs: TIMEOUT_MS,
    redirect: 'manual',
  })
  tooEarly = status === TOO_EARLY ? tooEarly + 1 : 0
  return status < 500 && (status !== TOO_EARLY || tooEarly >= MAX_TOO_EARLY)
}

/** report tells the latest state until SessionBay has it, one request at a time. */
async function report($: EngineInterface): Promise<void> {
  changes++
  if (isSending) return
  isSending = true
  let wait = FIRST_WAIT_MS
  for (let told = -1; told !== changes; ) {
    const count = changes
    const sent = news
    const isSettled = await send($, sent).catch(() => false)
    if (isSettled) {
      told = count
      news = without(news, sent)
      wait = FIRST_WAIT_MS
      continue
    }
    await $.clock.sleep(wait)
    wait = Math.min(wait * 2, LONGEST_WAIT_MS)
  }
  isSending = false
}

/** What came while the last report was on its way is still to be told. */
function without(now: News, sent: News): News {
  return {
    began: now.began === sent.began ? undefined : now.began,
    choice: now.choice === sent.choice ? undefined : now.choice,
    effort: now.effort === sent.effort ? undefined : now.effort,
  }
}

function hearTurn($: EngineInterface, model: string | undefined, level: string | undefined): void {
  const isNewModel = model !== undefined && model !== running
  const isNewEffort = level !== undefined && level !== lastEffort
  if (!isNewModel && !isNewEffort) return
  running = model ?? running
  if (isNewEffort) {
    lastEffort = level
    news = { ...news, effort: { level, at: Date.now() } }
  }
  void report($).catch(() => {})
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    running = await $.session.model()
    news = { ...news, began: await modelAtStart($, running) }
    await takePlace($) // last, so that the first report has all of it
    void report($).catch(() => {})
    $.clock.every(STILL_HERE_MS, () => {
      if (!isSending) void report($).catch(() => {})
    })
    return next(e)
  }).catch(($, e, next) => next(e))

  on('session.end', async ($, e, next) => {
    await place($)
    if (e.reason === 'other') await leavePlace($)
    return next(e)
  }).catch(($, e, next) => next(e))

  on('state.set', { plugin: 'engine', key: 'mode' }, async ($, e, next) => {
    const result = await next(e)
    void report($).catch(() => {})
    return result
  }).catch(($, e, next) => next(e))

  on('classic.PostModelSwitch', ($, e, next) => {
    running = e.to_model
    hasSwitchedInTurn = true
    lastEffort = undefined
    // What Claude changes by itself is shown, and is nobody's choice. Its default is one model here, also
    // where the next start would take "opusplan" for it.
    if (e.source !== 'auto') news = { ...news, effort: undefined, choice: { asked: e.requested_model, model: e.to_model, at: Date.now() } }
    void report($).catch(() => {})
    return next(e)
  }).catch(($, e, next) => next(e))

  on('turn.start', ($, e, next) => {
    if (e.agentId === undefined) hasSwitchedInTurn = false
    return next(e)
  }).catch(($, e, next) => next(e))

  on('classic.Stop', ($, e, next) => {
    if (!hasSwitchedInTurn) hearTurn($, e.model, e.effort?.level)
    return next(e)
  }).catch(($, e, next) => next(e))
}
