import { useEffect, useRef, useState } from 'react'
import { ScanQrCode } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { codeOfLoginLink } from '@/lib/loginLink'

/** The longest side of the picture that is searched. More is slower and finds nothing more. */
const SIDE = 800
const PAUSE_MS = 200

function noCamera(error: unknown): string {
  if (error instanceof DOMException && error.name === 'NotAllowedError')
    return 'The camera is not allowed here. Allow it in the settings of the browser, or type the code.'
  return 'The camera did not start. Type the code instead.'
}

/** What the camera sees, until it shows a login link of this address. */
function Viewfinder({ onCode }: { onCode: (code: string) => void }) {
  const [video, setVideo] = useState<HTMLVideoElement | null>(null)
  const [problem, setProblem] = useState('')

  useEffect(() => {
    if (!video) return
    let over = false
    let stream: MediaStream | undefined
    let timer: ReturnType<typeof setTimeout> | undefined

    const start = async () => {
      // Fetched only now: nobody else needs the decoder.
      const { default: decodeQR } = await import('qr/decode.js')
      if (over) return
      const seen = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' } })
      // Closed while the browser was asking: the camera must not stay on.
      if (over) return seen.getTracks().forEach((track) => track.stop())
      stream = seen
      video.srcObject = seen
      await video.play()

      const canvas = document.createElement('canvas')
      const context = canvas.getContext('2d', { willReadFrequently: true })
      if (!context) throw new Error('no canvas')
      const look = () => {
        if (over) return
        const scale = Math.min(1, SIDE / Math.max(video.videoWidth, video.videoHeight))
        canvas.width = Math.round(video.videoWidth * scale)
        canvas.height = Math.round(video.videoHeight * scale)
        let text = ''
        if (canvas.width && canvas.height) {
          context.drawImage(video, 0, 0, canvas.width, canvas.height)
          try {
            text = decodeQR(context.getImageData(0, 0, canvas.width, canvas.height))
          } catch {
            // No code in this picture.
          }
        }
        if (text) {
          const code = codeOfLoginLink(text, window.location.origin)
          if (code) return onCode(code)
          setProblem(`That is no login code for ${window.location.host}.`)
        }
        timer = setTimeout(look, PAUSE_MS)
      }
      look()
    }
    start().catch((error) => {
      if (!over) setProblem(noCamera(error))
    })

    return () => {
      over = true
      clearTimeout(timer)
      stream?.getTracks().forEach((track) => track.stop())
    }
  }, [video, onCode])

  return (
    <>
      <video ref={setVideo} muted playsInline aria-label="Camera" className="aspect-square max-h-[50vh] w-full rounded-xl bg-muted object-cover" />
      {problem && <p role="alert" className="text-sm text-destructive-text">{problem}</p>}
    </>
  )
}

/** Whether this page may ask for a camera: browsers give one only over https and on localhost. */
export const canScan = () => !!navigator.mediaDevices?.getUserMedia

export function ScanCode({ onCode, onFilled }: { onCode: (code: string) => void; onFilled: () => void }) {
  const [open, setOpen] = useState(false)
  const [found, setFound] = useState('')
  // Nothing but this button opens the dialog, so it does not know where the focus goes back to.
  const button = useRef<HTMLButtonElement>(null)
  const filled = useRef(false)

  useEffect(() => {
    if (!found) return
    setFound('')
    filled.current = true
    setOpen(false)
    onCode(found)
  }, [found, onCode])

  return (
    <>
      <Button ref={button} type="button" variant="outline" className="min-tap-44 w-full gap-2" onClick={() => {
        filled.current = false
        setOpen(true)
      }}>
        <ScanQrCode aria-hidden="true" className="h-4 w-4" />
        Scan QR code
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            if (filled.current) onFilled()
            else button.current?.focus()
          }}
        >
          <DialogHeader>
            <DialogTitle>Scan QR code</DialogTitle>
            <DialogDescription>Point the camera at the code in Settings, under Remote access, or of <code className="font-mono">sessionbay remote qr</code>.</DialogDescription>
          </DialogHeader>
          <Viewfinder onCode={setFound} />
        </DialogContent>
      </Dialog>
    </>
  )
}
