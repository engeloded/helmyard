import { useEditorSetup } from '@/hooks/useEditorSetup'
import { useShell } from '@/routes/shellContext'
import { EditorSetup } from './EditorSetup'

/** On the Settings page: VS Code in the browser. Nothing where it cannot be installed. */
export function EditorPanel() {
  const update = useShell().healthz?.editor_update
  const editor = useEditorSetup(JSON.stringify(update ?? null))
  if (!editor.setup?.supported && !editor.failure) return null
  return (
    <section id="editor" aria-label="VS Code in the browser">
      <h3 className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">VS Code in the browser</h3>
      <div className="glass rounded-[1.375rem] p-4 text-sm">
        <EditorSetup editor={editor} showUpdates />
      </div>
    </section>
  )
}
