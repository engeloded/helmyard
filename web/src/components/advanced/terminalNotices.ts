// What the terminal says when input may not have reached it.

import type { TerminalNotice } from "./terminalCopyPaste";

export const NOT_SENT: TerminalNotice = { text: "Not sent: the terminal was not connected.", failed: true };
export const KEYS_MAYBE_LOST: TerminalNotice = {
  text: "The connection was lost. Your last keys may not have arrived.",
  failed: true,
};
export const LINE_MAYBE_LOST: TerminalNotice = {
  text: "The connection was lost while sending. Your text is back in the box: look at the terminal before you send it again.",
  failed: true,
};
