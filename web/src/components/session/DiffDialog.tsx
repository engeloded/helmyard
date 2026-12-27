import { ChevronLeft, ChevronRight } from 'lucide-react'
import type { ChangedFile } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { folderName } from '@/lib/folderName'
import { CHANGES, Counts } from './ChangedFiles'
import { FileDiffText, type DiffSource } from './FileDiffText'
import { Tip } from '@/components/ui/tip'

interface DiffDialogProps {
  source: DiffSource
  files: ChangedFile[]
  path: string
  onPath: (path: string) => void
  onClose: () => void
}

/** DiffDialog shows how one file changed, with the way to the file before and after it. */
export function DiffDialog({ source, files, path, onPath, onClose }: DiffDialogProps) {
  const at = files.findIndex((file) => file.path === path)
  const file = files[at] as ChangedFile | undefined
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="grid-rows-[auto_minmax(0,1fr)] overflow-hidden md:max-w-5xl">
        <DialogHeader className="text-left">
          <DialogTitle className="break-all text-base">{folderName(path)}</DialogTitle>
          <DialogDescription className="break-all font-mono text-xs">{file?.from ? `${file.from} → ${path}` : path}</DialogDescription>
          <div className="flex items-center gap-3 text-xs text-muted-foreground">
            {file && <span>{CHANGES[file.change].word}</span>}
            {file && <Counts added={file.added} removed={file.removed} />}
            {files.length > 1 && at >= 0 && (
              <span className="ml-auto flex items-center gap-1">
                <Tip label="Previous file">
                  <Button size="sm" variant="ghost" className="h-8 w-8 p-0" aria-label="Previous file" disabled={at === 0} onClick={() => onPath(files[at - 1].path)}>
                    <ChevronLeft aria-hidden="true" className="h-4 w-4" />
                  </Button>
                </Tip>
                <span className="tabular-nums">
                  {at + 1} of {files.length}
                </span>
                <Tip label="Next file">
                  <Button size="sm" variant="ghost" className="h-8 w-8 p-0" aria-label="Next file" disabled={at === files.length - 1} onClick={() => onPath(files[at + 1].path)}>
                    <ChevronRight aria-hidden="true" className="h-4 w-4" />
                  </Button>
                </Tip>
              </span>
            )}
          </div>
        </DialogHeader>
        <div data-diff className="max-h-[68vh] min-h-24 overflow-auto rounded-xl border border-border bg-background/60 font-mono">
          <FileDiffText {...source} file={file ?? { path, change: 'modified' }} />
        </div>
      </DialogContent>
    </Dialog>
  )
}
