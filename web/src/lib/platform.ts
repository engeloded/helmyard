/** Whether the keyboard has a Mac's Cmd key, which takes the place of Ctrl in most shortcuts. */
export function isMac(): boolean {
  return navigator.platform.toUpperCase().includes('MAC')
}
