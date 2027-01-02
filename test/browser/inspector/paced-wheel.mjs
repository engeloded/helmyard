// Turns the wheel of a page on time, in a thread of its own with a connection of its own. The thread
// of the test also takes in every streamed image, and clearing those away can hold it up for longer
// than the time between two turns.
import { performance } from 'node:perf_hooks'
import { setTimeout as delay } from 'node:timers/promises'
import { parentPort, workerData } from 'node:worker_threads'

const { url, cursor, turns } = workerData
const socket = new WebSocket(url)
await new Promise((resolve, reject) => {
  socket.onopen = resolve
  socket.onerror = () => reject(new Error('no connection to the page for the wheel'))
})

let answered = 0
const answers = new Promise((resolve, reject) => {
  socket.onmessage = ({ data }) => {
    const { id, error } = JSON.parse(data)
    if (error) reject(new Error('wheel: ' + error.message))
    else if (id !== undefined && ++answered === turns.length) resolve()
  }
  socket.onclose = () => reject(new Error('the page closed the connection of the wheel'))
})
answers.catch(() => {}) // it is awaited below, after the last turn

parentPort.once('message', async () => {
  const times = []
  const start = performance.now()
  for (const [id, { offset, deltaY }] of turns.entries()) {
    const wait = start + offset - performance.now()
    if (wait > 0) await delay(wait)
    const timestamp = performance.timeOrigin + performance.now()
    times.push(timestamp)
    socket.send(JSON.stringify({
      id, method: 'Input.dispatchMouseEvent',
      params: { type: 'mouseWheel', ...cursor, deltaX: 0, deltaY, timestamp: timestamp / 1000 },
    }))
  }
  await answers
  parentPort.postMessage({ inputTimes: times, inputStart: performance.timeOrigin + start })
  parentPort.close()
  socket.onclose = null
  socket.close()
})
parentPort.postMessage('ready')
