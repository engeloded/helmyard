export { FEW_PAGES, NAV_ITEMS, isActive, navItems, type NavItem } from '@/lib/navigation'

/** The name of the app, in the header. */
export function Brand() {
  return (
    <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-[15px] font-semibold tracking-tight">
      <img src="/icons/icon-192.png" alt="" width="20" height="20" className="hidden shrink-0 min-[420px]:block" />
      SessionBay
    </span>
  )
}
