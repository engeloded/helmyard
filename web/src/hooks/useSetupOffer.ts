import { useEffect, useRef } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'

/** A new install opens its setup, once for each load of the page. Whoever leaves the setup is let go,
 *  also when the page was loaded there: `isNew` can be from before the setup was done. */
export function useSetupOffer(isNew: boolean) {
  const navigate = useNavigate()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const offered = useRef(false)
  useEffect(() => {
    if (pathname === '/setup') offered.current = true
    if (!isNew || offered.current || pathname !== '/') return
    offered.current = true
    void navigate({ to: '/setup', replace: true })
  }, [isNew, pathname, navigate])
}
