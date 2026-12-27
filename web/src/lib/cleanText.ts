/** A whole sequence of a terminal: a control sequence, a string such as a title or a link with its
 *  end, or a short one. Each may also start with its C1 byte. */
// eslint-disable-next-line no-control-regex
const ESCAPE_SEQUENCE = /(?:\u001b\[|\u009b)[0-?]*[ -/]*[@-~]|(?:\u001b[\]PX^_]|[\u0090\u0098\u009d\u009e\u009f])[^\u0007\u001b\u009c\n]*(?:\u0007|\u001b\\|\u009c)|\u001b[ -/]*[0-~]/g

/** plainText is a text as the daemon types it (harness.PlainText there does the same): without
 *  escape sequences and control characters, except for line breaks and tabs. */
export const plainText = (text: string) =>
  text
    .replace(/\p{Surrogate}/gu, '\ufffd')
    .replace(/\r\n?/g, '\n')
    .replace(ESCAPE_SEQUENCE, '')
    // eslint-disable-next-line no-control-regex
    .replace(/[\u0000-\u0008\u000b-\u001f\u007f-\u009f]/g, '')

/** What to give the daemon for a written text that the page shows cleaned: the cleaned one. But one
 *  that only cleaning brought to begin with "/" or "!" goes as written, so that the daemon sees
 *  that and runs nothing. */
export const textToSend = (written: string, cleaned: string) =>
  /^[/!]/.test(cleaned) && !written.trim().startsWith(cleaned[0]) ? written : cleaned
