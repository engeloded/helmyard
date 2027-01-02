import type { AgentPlan } from '@/api/agentConfig'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { agentName } from '@/lib/agentNames'

/** What a save does, file by file, before it is done. */
export function AgentPlanDialog({ plan, saving, onSave, onClose }: { plan: AgentPlan; saving: boolean; onSave: () => void; onClose: () => void }) {
  const risks = plan.files.flatMap((file) => file.risks ?? [])
  return (
    <Dialog open onOpenChange={(open) => !open && !saving && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Save these changes?</DialogTitle>
          <DialogDescription>They hold for every session of the agent, also outside SessionBay. A copy of each file is kept beside it.</DialogDescription>
        </DialogHeader>
        <div className="max-h-[50vh] space-y-4 overflow-y-auto text-sm">
          {risks.length > 0 && (
            <ul role="alert" className="space-y-1 text-warning-foreground">
              {risks.map((risk) => (
                <li key={risk}>{risk}</li>
              ))}
            </ul>
          )}
          {plan.files.map((file) => (
            <div key={file.path + file.harness} className="space-y-1.5">
              <p className="break-words text-muted-foreground">
                {agentName(file.harness)}, in <span className="break-all font-mono text-[13px]">{file.path}</span>
              </p>
              <pre className="whitespace-pre-wrap break-all rounded-lg bg-muted px-3 py-2 font-mono text-[13px]">{file.lines.join('\n')}</pre>
              {file.notes?.map((note) => (
                <p key={note} className="text-xs text-muted-foreground">
                  {note}
                </p>
              ))}
            </div>
          ))}
          <p className="text-muted-foreground">Running sessions may need a restart to take them up.</p>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={saving}>
            Cancel
          </Button>
          <Button onClick={onSave} disabled={saving}>
            {saving ? 'Saving…' : 'Save'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
