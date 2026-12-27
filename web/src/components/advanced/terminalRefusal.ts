import { APIError } from "@/api/types";

/** A good reason not to go on trying to connect. */
export interface TerminalRefusal {
  text: string;
  /** It may pass without the user of this page: a viewer leaves, or the session is resumed. */
  mayPass?: boolean;
  /** The session has no live terminal at all. */
  noTerminal?: boolean;
}

export const TERMINAL_ENDED: TerminalRefusal = { text: "The terminal has ended.", noTerminal: true, mayPass: true };

function refusalOf(status: number): TerminalRefusal | null {
  switch (status) {
    case 401:
    case 403:
      return { text: "The daemon did not accept this page. Reload it to sign in again." };
    case 404:
    case 409:
      return TERMINAL_ENDED;
    case 429:
      return { text: "Too many viewers have this terminal open. Close one to connect here.", mayPass: true };
    default:
      return null;
  }
}

/** Asks the daemon why it refused a connection: the browser does not tell. Null means that it
 *  would accept one, or that it did not answer. */
export async function findRefusal(check: () => Promise<void>): Promise<TerminalRefusal | null> {
  try {
    await check();
    return null;
  } catch (error) {
    return error instanceof APIError ? refusalOf(error.status) : null;
  }
}
