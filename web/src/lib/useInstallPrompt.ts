import { useCallback, useSyncExternalStore } from 'react'
import { askToInstall, currentOffer, onOffer } from '@/pwa/installPrompt'
import type { ToastFn } from '@/routes/shellContext'

// What the Install button and the recommendation show: see pwa/installPrompt.ts.
export interface InstallPromptState {
  available: boolean
  onInstall: () => Promise<void>
}

export function useInstallPrompt(toast: ToastFn): InstallPromptState {
  const { prompt, declined } = useSyncExternalStore(onOffer, currentOffer)

  const onInstall = useCallback(async () => {
    if (!declined) return askToInstall()
    toast({
      key: 'install-again',
      title: 'Reload to install',
      description: 'The browser asks once for each page. Reload, then choose Install again.',
      sticky: true,
      action: { label: 'Reload', onClick: () => window.location.reload() },
    })
  }, [declined, toast])

  return { available: prompt !== null || declined, onInstall }
}
