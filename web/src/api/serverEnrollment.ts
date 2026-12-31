import { feedSubprotocol, resolveWsBase } from './client'
import type { EnrollmentConnection, EnrollmentEvent, ServerEnrollment } from './servers'

export function openServerEnrollment(server: ServerEnrollment, onEvent: (event: EnrollmentEvent) => void): EnrollmentConnection {
  const socket = new WebSocket(`${resolveWsBase()}/servers/enroll/ws`, [feedSubprotocol])
  const close = () => {
    socket.onopen = socket.onmessage = socket.onclose = null
    socket.close()
  }
  socket.onopen = () => socket.send(JSON.stringify({ type: 'start', ...server }))
  socket.onmessage = ({ data }) => {
    let event: EnrollmentEvent
    try {
      event = JSON.parse(String(data)) as EnrollmentEvent
      if (!['prompt', 'notice', 'review', 'added', 'error'].includes(event.type)) throw new Error()
    } catch {
      close()
      onEvent({ type: 'error', error: 'SessionBay sent an unexpected SSH setup response' })
      return
    }
    onEvent(event)
  }
  socket.onclose = () => onEvent({ type: 'error', error: 'The SSH setup connection closed. Try again' })
  return {
    send: (reply) => {
      if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(reply))
    },
    close,
  }
}
