// The art of each season is loaded when its palette is the page's. bay has none of its own: it is the
// cove as it is.
import { useEffect, useState, useSyncExternalStore, type ReactNode } from 'react'
import { currentPalette, onPalette, type Palette } from '@/lib/palette'

/** What lies on one side of the cove, drawn from that side's edge. */
export interface Shore {
  /** Behind the hills: the sun and the clouds. */
  sky?: ReactNode
  /** On the hills and along the shore. It is drawn again in the water. */
  land?: ReactNode
  /** On the water, in front of the shore. */
  water?: ReactNode
  /** In the air, in front of all. */
  air?: ReactNode
}

export interface SeasonArt {
  left: Shore
  right: Shore
  /** Over the whole width: what falls or floats everywhere. */
  over?: ReactNode
  /** The season has trees of its own in place of the pines. */
  ownPines?: boolean
  /** Snow lies on the roofs and the boats. */
  snow?: boolean
}

const LOADERS: Partial<Record<Palette, () => Promise<{ default: SeasonArt }>>> = {
  fern: () => import('./seasons/fern'),
  lagoon: () => import('./seasons/lagoon'),
  lichen: () => import('./seasons/lichen'),
  iris: () => import('./seasons/iris'),
}

const loaded = new Map<Palette, SeasonArt>()

/** The palette of the page, which the drawings follow. */
export const usePalette = () => useSyncExternalStore(onPalette, currentPalette)

export const isPlain = (palette: Palette) => palette === 'paper' || palette === 'graphite'

export function useSeason(palette: Palette): SeasonArt | undefined {
  const [, setCount] = useState(0)
  useEffect(() => {
    const load = LOADERS[palette]
    if (!load || loaded.has(palette)) return
    let gone = false
    // A browser that cannot load it, as one that is offline, keeps the cove without its season.
    void load().then(
      (art) => {
        loaded.set(palette, art.default)
        if (!gone) setCount((count) => count + 1)
      },
      () => {},
    )
    return () => void (gone = true)
  }, [palette])
  return loaded.get(palette)
}
