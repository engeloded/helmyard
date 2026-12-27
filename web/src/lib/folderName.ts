/** The last part of a path. */
export const folderName = (path: string) => path.split('/').filter(Boolean).pop() ?? path
