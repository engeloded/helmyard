import { useNavigate } from '@tanstack/react-router'
import { useShortcut } from '@/lib/keys/hear'

/** Opens the page of the shortcuts by its keys. */
export function useKeysPage() {
  const navigate = useNavigate()
  useShortcut({ command: 'shortcuts', act: () => void navigate({ to: '/settings/$section', params: { section: 'keyboard' } }) })
}
