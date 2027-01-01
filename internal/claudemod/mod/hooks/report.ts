// Tells Helmyard which model, effort and permission mode this Claude has, when it starts and after
// each change. It only looks: every hook hands on what it was given, so nothing is added to the
// conversation, drawn or decided here. An answer that does not come is asked for again, in silence.
import type { EngineInterface, Register } from 'claude-code'

/** What a person chose: `asked` is a name such as "opus", null for the default. */
interface Choice {
  asked: string | null
  model: string
}

/** What Helmyard does not have yet. Once it has it, a later report must not say it again: the person
 *  can have chosen something else since, in a way that nothing tells here. */
interface News {
  began?: string
  choice?: Choice
  effort?: string
}

const FIRST_WAIT_MS = 1000
const LONGEST_WAIT_MS = 15_000
const TIMEOUT_MS = 5000
// Helmyard can be a moment behind: it is still starting the session, or has yet to see that the
// person went to another conversation.
const TOO_EARLY = 409
const MAX_TOO_EARLY = 20

let news: News = {}
// The model that answers. Claude can take another one by itself, as in plan mode.
let running: string | undefined
let lastEffort: string | undefined
// The end of a turn tells of the model that it began with, which is not the one chosen meanwhile.
let hasSwitchedInTurn = false
let changes = 0
let isSending = false
let tooEarly = 0

/** What no choice of a model stands for. "opusplan" is two models, so its name is kept. */
async function modelAtStart($: EngineInterface): Promise<string> {
  const named = (await $.env.get('ANTHROPIC_MODEL')) || (await $.settings.read({ key: 'model' }))
  return named === 'opusplan' ? named : $.session.model()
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
  const url = await $.env.get('HELMYARD_REPORT_URL')
  const secret = await $.env.get('HELMYARD_REPORT_SECRET')
  const run = await $.env.get('HELMYARD_RUN_ID')
  if (!url || !secret || !run || (await goesByProxy($, url))) return true
  const { value: mode } = await $.state.get({ plugin: 'engine', key: 'mode' })
  const { status } = await $.http.fetch(url, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-helmyard-report': secret },
    body: JSON.stringify({ run, conversation: await $.session.id(), model: running, mode, ...told }),
    timeoutMs: TIMEOUT_MS,
    redirect: 'manual',
  })
  tooEarly = status === TOO_EARLY ? tooEarly + 1 : 0
  return status < 500 && (status !== TOO_EARLY || tooEarly >= MAX_TOO_EARLY)
}

/** report tells the latest state until Helmyard has it, one request at a time. */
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

function hearTurn($: EngineInterface, model: string | undefined, effort: string | undefined): void {
  const isNewModel = model !== undefined && model !== running
  const isNewEffort = effort !== undefined && effort !== lastEffort
  if (!isNewModel && !isNewEffort) return
  running = model ?? running
  if (isNewEffort) {
    lastEffort = effort
    news = { ...news, effort }
  }
  void report($).catch(() => {})
}

export const register: Register = on => {
  on('session.start', async ($, e, next) => {
    running = await $.session.model()
    news = { ...news, began: await modelAtStart($) }
    void report($).catch(() => {})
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
    // What Claude changes by itself is shown, and is nobody's choice.
    if (e.source !== 'auto') news = { ...news, effort: undefined, choice: { asked: e.requested_model, model: e.to_model } }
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
