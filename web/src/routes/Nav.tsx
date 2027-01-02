export { FEW_PAGES, NAV_ITEMS, hasTasks, isActive, navItems, type NavItem } from '@/lib/navigation'

/** The name of the app, in the header. */
export function Brand() {
  return (
    <span className="inline-flex items-center gap-1.5 whitespace-nowrap font-display text-[0.9375rem] tracking-[-0.015em]">
      <img src="/icons/icon-192.png" alt="" width="20" height="20" className="hidden size-4 shrink-0 min-[390px]:block min-[420px]:size-5" />
      SessionBay
    </span>
  )
}
