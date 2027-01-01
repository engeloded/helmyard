interface SentLine {
  readonly id: number;
  readonly line: string;
}

/** What was typed for a terminal on a phone and is not known to have arrived there. */
export interface CommandDraft {
  /** In the box, not sent. */
  readonly text: string;
  /** Sent, in this order, and not confirmed yet. */
  readonly sending: readonly SentLine[];
  /** Lines came back into the box that may have arrived. The user has not been told yet. */
  readonly returned: boolean;
}

const EMPTY: CommandDraft = { text: "", sending: [], returned: false };

let lastId = 0;
/** Names a line, since lines on two connections may be answered in any order. The names need not
 *  outlive the page: a new one has no connection that could answer for them. */
export const newLineId = () => ++lastId;

export const lineSent = (draft: CommandDraft, id: number, line: string): CommandDraft => ({
  ...draft,
  text: "",
  sending: [...draft.sending, { id, line }],
});

export const lineArrived = (draft: CommandDraft, id: number): CommandDraft => ({
  ...draft,
  sending: draft.sending.filter((sent) => sent.id !== id),
});

/** Puts a line that was not confirmed back into the box, before what is there. */
export const lineLost = (draft: CommandDraft, id: number): CommandDraft => {
  const lost = draft.sending.find((sent) => sent.id === id);
  if (!lost) return draft;
  return { text: [lost.line, draft.text].filter(Boolean).join(" "), sending: lineArrived(draft, id).sending, returned: true };
};

const allLost = (draft: CommandDraft): CommandDraft =>
  draft.sending.reduceRight((left, { id }) => lineLost(left, id), draft);

const isSentLine = (value: unknown): value is SentLine => {
  const { id, line } = (value ?? {}) as Partial<SentLine>;
  return typeof id === "number" && typeof line === "string";
};

// The drafts outlive the box they are typed into, since an answer may come after the user left the
// terminal. The browser's copy outlives the page: a phone reloads pages it had put away.
const drafts = new Map<string, CommandDraft>();
const listeners = new Set<() => void>();

const STORAGE_PREFIX = "sessionbay-command-draft:";
const storageKey = (terminal: string) => STORAGE_PREFIX + terminal;

function parse(stored: string): CommandDraft {
  const { text, sending, returned } = JSON.parse(stored) as Partial<CommandDraft>;
  return {
    text: typeof text === "string" ? text : "",
    sending: Array.isArray(sending) ? sending.filter(isSentLine) : [],
    returned: returned === true,
  };
}

function load(terminal: string): CommandDraft {
  try {
    const stored = sessionStorage.getItem(storageKey(terminal));
    // The page that waited for the answers is gone.
    return stored ? allLost(parse(stored)) : EMPTY;
  } catch (error) {
    console.debug("The browser has no draft for this terminal:", error);
    return EMPTY;
  }
}

export function getDraft(terminal: string): CommandDraft {
  const known = drafts.get(terminal);
  if (known) return known;
  const draft = load(terminal);
  drafts.set(terminal, draft);
  return draft;
}

export function changeDraft(terminal: string, change: (draft: CommandDraft) => CommandDraft): void {
  const draft = change(getDraft(terminal));
  drafts.set(terminal, draft);
  try {
    if (draft.text || draft.sending.length > 0) sessionStorage.setItem(storageKey(terminal), JSON.stringify(draft));
    else sessionStorage.removeItem(storageKey(terminal));
  } catch (error) {
    console.debug("The browser does not keep the draft:", error); // This page still has it.
  }
  for (const tell of listeners) tell();
}

/** Forgets all drafts: they can hold secrets, and whoever uses this browser after a logout must not
 *  find them. A line that is still on its way is not brought back. */
export function clearDrafts(): void {
  drafts.clear();
  try {
    for (const key of Object.keys(sessionStorage)) if (key.startsWith(STORAGE_PREFIX)) sessionStorage.removeItem(key);
  } catch (error) {
    console.debug("The browser keeps no drafts:", error);
  }
  for (const tell of listeners) tell();
}

export function subscribeToDrafts(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}
