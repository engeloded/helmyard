import type { ReactNode, Ref } from 'react'

/** A part of the section, headed as the list of devices is. */
export function Panel({ title, headingRef, children }: { title: string; headingRef?: Ref<HTMLHeadingElement>; children: ReactNode }) {
  return (
    <section aria-label={title}>
      <h3 ref={headingRef} tabIndex={-1} className="mb-2 px-1.5 text-sm font-semibold outline-none">
        {title}
      </h3>
      {children}
    </section>
  )
}

export function Pane({ children }: { children: ReactNode }) {
  return <div className="glass space-y-3 rounded-[1.375rem] p-4 text-sm">{children}</div>
}
