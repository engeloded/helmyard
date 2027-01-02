import { useEffect, useState } from 'react'
import { useRouter } from '@tanstack/react-router'
import { AUTH_INVALID_EVENT, checkLogin } from '@/api/client'
import { APIError } from '@/api/types'
import { clearDrafts } from '@/components/advanced/commandDraft'
import { rememberPage } from '@/lib/afterLogin'
import { forgetTyped } from '@/lib/tasks/origins'
import { askWindow } from '@/lib/workspace/ask'
import { IN_PANE } from '@/lib/workspace/pane'

/** Whether this browser is logged in. When it is not, the login page takes over. A daemon that
 *  does not answer says nothing about the login: the app then opens and shows that it is down. */
export function useLoginState(): 'checking' | 'in' {
  const router = useRouter()
  const [state, setState] = useState<'checking' | 'in'>('checking')

  useEffect(() => {
    let left = false
    const toLogin = () => {
      if (left) return
      left = true
      forgetTyped()
      // The login is the window's own page.
      if (IN_PANE) return askWindow('login')
      clearDrafts()
      const { pathname, href } = router.state.location
      // The selection is part of the pull request address.
      rememberPage(pathname === '/pulls' || pathname === '/pulls/' ? href : pathname)
      void router.navigate({ to: '/login', replace: true })
    }
    window.addEventListener(AUTH_INVALID_EVENT, toLogin)
    checkLogin().then(
      () => setState('in'),
      (error: unknown) => {
        if (error instanceof APIError && error.status === 401) toLogin()
        else setState('in')
      },
    )
    return () => {
      left = true
      window.removeEventListener(AUTH_INVALID_EVENT, toLogin)
    }
  }, [router])

  return state
}
