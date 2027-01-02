/** Where this run of the session reports. */
export interface Place {
  url: string
  secret: string
  run: string
}

declare module 'claude-code' {
  interface PluginState {
    sessionbay: { place: Place }
  }
}
