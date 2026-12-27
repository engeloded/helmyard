import { ALargeSmall } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useChatTextSize } from './textSizeChoice'

/** ChatTextSize makes the conversation and the message box larger, and in the end as they were. */
export function ChatTextSize({ className }: { className?: string }) {
  const { size, next, change } = useChatTextSize()
  return (
    <Button size="sm" variant="ghost" className={cn('h-9 shrink-0 gap-1.5 px-2', className)} aria-label={`Text size ${size}%, change to ${next}%`} title={`Text size: ${size}%`} onClick={change}>
      <ALargeSmall aria-hidden="true" className="h-[18px] w-[18px]" />
      <span className="text-xs tabular-nums text-muted-foreground">{size}%</span>
    </Button>
  )
}
