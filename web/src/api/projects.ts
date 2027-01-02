/** A project of the configuration, as the live list names it. */
export interface ProjectFolder {
  name: string
  folder: string
  /** More folders of the project, which an older server does not say. */
  folders?: string[]
  /** The key of its server, absent for this one. The page adds it. */
  server?: string
}
