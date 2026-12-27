import * as net from 'net'

interface Connection {
  isTerminal: boolean
  isFrozen: boolean
  held: (() => void)[]
  end: () => void
}

/** A hop on the way to the daemon that can stop to pass on what a terminal sends and gets, closes
 *  nothing, and passes it all on later: a phone's network as it fails. Other requests go through. */
export class FreezingHop {
  private server?: net.Server
  private readonly connections = new Set<Connection>()

  /** Returns the address to use in place of the app's, under the same name. */
  async listen(appURL: string): Promise<string> {
    const { hostname, port } = new URL(appURL)
    this.server = net.createServer((page) => {
      const daemon = net.connect(Number(port), '127.0.0.1')
      const connection: Connection = {
        isTerminal: false, isFrozen: false, held: [],
        end: () => { page.destroy(); daemon.destroy() },
      }
      this.connections.add(connection)
      const pass = (act: () => void) => { if (connection.isFrozen) connection.held.push(act); else act() }
      page.on('data', (data) => {
        connection.isTerminal ||= /^GET \S*\/terminal\?/m.test(data.toString('latin1'))
        pass(() => daemon.write(data))
      })
      daemon.on('data', (data) => pass(() => page.write(data)))
      page.on('close', () => pass(() => daemon.end()))
      daemon.on('close', () => pass(() => page.end()))
      for (const socket of [page, daemon]) socket.on('error', () => socket.destroy())
    })
    await new Promise<void>((done) => this.server!.listen(0, '127.0.0.1', done))
    return `http://${hostname}:${(this.server.address() as net.AddressInfo).port}`
  }

  /** Freezes the terminals that are open now. Those opened later work. */
  freeze(): void {
    for (const connection of this.connections) connection.isFrozen = connection.isTerminal
  }

  thaw(): void {
    for (const connection of this.connections) {
      connection.isFrozen = false
      for (const act of connection.held.splice(0)) act()
    }
  }

  close(): void {
    for (const connection of this.connections) connection.end()
    this.server?.close()
  }
}
