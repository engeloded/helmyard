import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'

const KEYS: [string[], string][] = [
  [['↓', 'j'], 'Next ticket'],
  [['↑', 'k'], 'Ticket before'],
  [['Enter'], 'Open the ticket'],
  [['Esc'], 'Close the ticket, or select none'],
  [['x'], 'Select the ticket'],
  [['s'], 'Change the status'],
  [['e'], 'Edit the title'],
  [['c'], 'New ticket'],
  [['/'], 'Filter by words'],
  [['f'], 'Choose filters'],
  [['←', '→'], 'Fold or open in the tree'],
  [['?'], 'This list'],
]

export function KeysDialog({ onClose }: { onClose: () => void }) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Keys</DialogTitle>
          <DialogDescription>They work while no field has the focus.</DialogDescription>
        </DialogHeader>
        <dl className="grid grid-cols-[auto_1fr] items-center gap-x-4 gap-y-2 text-sm">
          {KEYS.map(([keys, what]) => (
            <div key={what} className="contents">
              <dt className="flex gap-1">
                {keys.map((key) => (
                  <kbd key={key} className="min-w-7 rounded-md border border-border bg-muted px-1.5 py-0.5 text-center font-mono text-xs">
                    {key}
                  </kbd>
                ))}
              </dt>
              <dd>{what}</dd>
            </div>
          ))}
        </dl>
      </DialogContent>
    </Dialog>
  )
}
