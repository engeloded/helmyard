import { useState, type ComponentType, type ReactNode } from 'react'
import { useBackLayer } from '@/lib/backLayers'

interface LayerProps {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  children?: ReactNode
}

/** layered makes of a Radix root one that the Back button closes. */
export function layered<P extends LayerProps>(Root: ComponentType<P>) {
  return function Layered({ open, defaultOpen = false, onOpenChange, ...rest }: P & { /** Off for one that comes up in the middle of a Back. */ backCloses?: boolean }) {
    const [own, setOwn] = useState(defaultOpen)
    const isOpen = open ?? own
    const change = (next: boolean) => {
      setOwn(next)
      onOpenChange?.(next)
    }
    const { backCloses = true, ...props } = rest
    useBackLayer(isOpen && backCloses, () => change(false))
    return <Root {...(props as unknown as P)} open={isOpen} onOpenChange={change} />
  }
}
