import { useRoom } from './sidebar'

/** There is room for a panel beside the page's own column. */
export const useWideScreen = (): boolean => useRoom({ alone: 1200, beside: 1120 })
