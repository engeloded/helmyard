import { Plus } from 'lucide-react'
import { FolderField } from '@/components/FolderField'
import { FolderList } from '@/components/FolderList'
import { inputClass } from '@/components/settings/inputClass'
import { Button } from '@/components/ui/button'
import { useFolderChoices } from '@/hooks/useFolderChoices'
import { withTilde } from '@/lib/folderRows'
import { NO_TASKS, type Draft } from '@/lib/setupText'

/** Why a folder cannot be used, by the folder as it was typed. */
export type WrongFolders = Record<string, string>

const plain = { spellCheck: false, autoCapitalize: 'none', autoCorrect: 'off', autoComplete: 'off' } as const

const SAVED = 'setup-saved-key'

/** The folders of the projects. */
export function FolderStep({ draft, onChange, wrong = {} }: { draft: Draft; onChange: (next: Draft) => void; wrong?: WrongFolders }) {
  const choices = useFolderChoices()
  const home = choices?.find((one) => one.home)?.path ?? ''
  const setProject = (at: number, change: Partial<Draft['projects'][number]>) =>
    onChange({ ...draft, projects: draft.projects.map((project, i) => (i === at ? { ...project, ...change } : project)) })
  return (
    <div className="space-y-5 text-sm">
      <div className="space-y-2">
        <p className="font-medium">Project folders</p>
        <p className="text-muted-foreground">The home page offers them to start in. The key is a short name. For tickets it is the part before the number, such as PROJ. You can leave this empty.</p>
        {draft.projects.some((one) => one.saved) && (
          <p id={SAVED} className="text-muted-foreground">
            The key of a saved project is fixed here. To rename it, change the configuration file.
          </p>
        )}
        {draft.projects.map((project, i) => (
          <div key={i} role="group" aria-label={`Project ${i + 1}`} className="space-y-1">
            <div className="flex gap-2">
              <input className={`${inputClass} !w-28 shrink-0 read-only:bg-muted read-only:text-muted-foreground`} readOnly={project.saved} aria-describedby={project.saved ? SAVED : undefined} aria-label="Key" placeholder="PROJ" value={project.name} onChange={(e) => setProject(i, { name: e.target.value.trim() })} {...plain} />
              <FolderField className={`${inputClass} font-mono md:text-[13px]`} aria-label="Folder" placeholder="~/code/project" value={project.folder} choices={choices} onPick={(folder) => setProject(i, { folder })} />
            </div>
            <FolderList
              label={`More folders of ${project.name || `project ${i + 1}`}`}
              // The daemon says them in full. With ~ they are as the file has them, and more of each can be seen.
              folders={project.folders.map((folder) => withTilde(folder, home))}
              besides={[project.folder]}
              choices={choices}
              project={project.name || undefined}
              rowLabel={(at) => `Folder ${at + 2} of ${project.name || `project ${i + 1}`}`}
              addLabel="Add another folder"
              quiet
              onChange={(folders) => setProject(i, { folders })}
            />
            {[...new Set([project.folder, ...project.folders])]
              .filter((folder) => wrong[folder])
              .map((folder) => (
                <p key={folder} role="alert" className="break-words text-warning-foreground">
                  {folder}: {wrong[folder]}. No session can start there. Correct it, or press Next again to keep it.
                </p>
              ))}
          </div>
        ))}
        <Button variant="outline" size="sm" className="gap-1" onClick={() => onChange({ ...draft, projects: [...draft.projects, { name: '', folder: '', folders: [], tasks: NO_TASKS }] })}>
          <Plus aria-hidden="true" className="h-4 w-4" />
          Add a project
        </Button>
      </div>
    </div>
  )
}
