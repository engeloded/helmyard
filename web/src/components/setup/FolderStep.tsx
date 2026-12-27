import { Plus } from 'lucide-react'
import { BrowseFolder } from '@/components/FolderPicker'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import type { Draft } from '@/lib/setupText'

const plain = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

/** The shell and the folders of the projects. */
export function FolderStep({ draft, onChange }: { draft: Draft; onChange: (next: Draft) => void }) {
  const setProject = (at: number, change: Partial<Draft['projects'][number]>) =>
    onChange({ ...draft, projects: draft.projects.map((project, i) => (i === at ? { ...project, ...change } : project)) })
  return (
    <div className="space-y-5 text-sm">
      <label className="block space-y-1">
        <span className="font-medium">Shell</span>
        <span className="block text-muted-foreground">What a session without an agent runs: the program, then one argument on each line.</span>
        <textarea className={`${inputClass} font-mono md:text-[13px]`} rows={2} value={draft.shell} onChange={(e) => onChange({ ...draft, shell: e.target.value })} {...plain} />
      </label>
      <div className="space-y-2">
        <p className="font-medium">Project folders</p>
        <p className="text-muted-foreground">The home page offers them to start in. The key is a short name. With tickets from Jira it is the part before the number, such as PROJ. You can leave this empty.</p>
        {draft.projects.map((project, i) => (
          <div key={i} role="group" aria-label={`Project ${i + 1}`} className="flex gap-2">
            <input className={`${inputClass} !w-28 shrink-0`} aria-label="Key" placeholder="PROJ" value={project.name} onChange={(e) => setProject(i, { name: e.target.value.trim() })} {...plain} />
            <input className={`${inputClass} font-mono md:text-[13px]`} aria-label="Folder" placeholder="~/code/project" value={project.folder} onChange={(e) => setProject(i, { folder: e.target.value })} {...plain} />
            <BrowseFolder value={project.folder} onPick={(folder) => setProject(i, { folder })} />
          </div>
        ))}
        <Button variant="outline" size="sm" className="gap-1" onClick={() => onChange({ ...draft, projects: [...draft.projects, { name: '', folder: '' }] })}>
          <Plus aria-hidden="true" className="h-4 w-4" />
          Add a project
        </Button>
      </div>
    </div>
  )
}
