import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import type { Keyboard } from '@/lib/keys/rules'

export function ResetAllKeys({ keyboard, onReset }: { keyboard: Keyboard; onReset: () => void }) {
  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button variant="outline" size="sm" className="min-tap-44">
          Reset all
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Reset all shortcuts?</AlertDialogTitle>
          <AlertDialogDescription>
            Every command gets its first keys back on {keyboard === 'mac' ? 'a Mac' : 'Windows and Linux'}. What you changed there is lost.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Keep mine</AlertDialogCancel>
          <AlertDialogAction onClick={onReset}>Reset all</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
