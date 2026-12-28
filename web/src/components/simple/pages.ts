import { LayoutDashboard } from 'lucide-react'
import type { NavItem } from '@/routes/Nav'

/** The sidebar has the sessions, so the home page beside it is only an overview. */
export const asOverview = (item: NavItem): NavItem => (item.to === '/' ? { label: 'Overview', to: '/', match: 'exact', icon: LayoutDashboard } : item)
