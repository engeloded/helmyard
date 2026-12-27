import {
  Toast,
  ToastAction,
  ToastClose,
  ToastDescription,
  ToastTitle,
  ToastViewport,
} from '@/components/ui/toast'
import type { ToastMessage } from '@/hooks/useToast'

interface ToasterProps {
  toasts: ToastMessage[]
  onDismiss: (id: string) => void
}

/** Toaster draws the toasts. The endless duration turns off the timer of Radix, which would
 *  close every toast after five seconds: useToast decides which ones go by themselves. */
export function Toaster({ toasts, onDismiss }: ToasterProps) {
  return (
    <>
      <ToastViewport />
      {toasts.map((t) => (
        <Toast
          key={t.id}
          variant={t.variant}
          open={true}
          duration={Infinity}
          onOpenChange={(open) => {
            if (open) return
            t.onDismiss?.()
            onDismiss(t.id)
          }}
        >
          <div className="grid min-w-0 gap-1 [overflow-wrap:anywhere]">
            <ToastTitle>{t.title}</ToastTitle>
            {t.description && <ToastDescription>{t.description}</ToastDescription>}
            {t.link && (
              <a href={t.link.href} target="_blank" rel="noreferrer" className="min-tap-44 inline-flex items-center justify-self-start text-sm font-medium underline underline-offset-2">
                {t.link.label}
              </a>
            )}
          </div>
          {(t.action || t.decline) && (
            <div className="flex shrink-0 flex-col gap-2">
              {t.action && (
                <ToastAction altText={t.action.label} className="min-tap-44" onClick={t.action.onClick}>
                  {t.action.label}
                </ToastAction>
              )}
              {t.decline && (
                <ToastAction altText={t.decline} className="min-tap-44 border-transparent text-muted-foreground">
                  {t.decline}
                </ToastAction>
              )}
            </div>
          )}
          <ToastClose aria-label="Dismiss" />
        </Toast>
      ))}
    </>
  )
}
