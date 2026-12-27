/** isShellLine says that a text from the message box runs in a shell, as the agents have it in their
 *  terminal. With a space before the "!" it is a message. */
export const isShellLine = (text: string) => text.startsWith('!')

/** asMessage keeps a text that was a message from becoming a shell line in the message box. */
export const asMessage = (text: string) => (isShellLine(text) ? ` ${text}` : text)
