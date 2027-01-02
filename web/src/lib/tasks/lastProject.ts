const STORAGE_KEY = 'tasks-project'

/** The project whose tickets this browser showed last. */
export const lastProject = () => window.localStorage.getItem(STORAGE_KEY) ?? undefined

export const keepProject = (name: string) => window.localStorage.setItem(STORAGE_KEY, name)
