// A message of several lines is a paste, and its Enter follows a moment later. What is typed in
// between goes after that Enter, so that input keeps its order.

import type { Delivery, TerminalLink } from "./terminalLink";

/** A program takes a paste in before the Enter that sends it. */
export const SUBMIT_AFTER_PASTE_MS = 150;

interface Waiting {
  run: () => void;
  /** For when the connection it was meant for has gone by then. */
  lost: () => void;
}

interface Options {
  link: () => TerminalLink | null;
  /** Counts the times that the connection was not there. */
  gaps: () => number;
  /** Something that was to go did not. */
  onNotSent: () => void;
}

export function createInputOrder({ link, gaps, onNotSent }: Options) {
  let enter: { link: TerminalLink; gaps: number; next: Waiting[] } | null = null;
  const isSame = (behind: { link: TerminalLink; gaps: number }) => behind.link === link() && behind.gaps === gaps();

  /** Runs `run` now, or after a waiting Enter. */
  const inOrder = (run: () => void, lost: () => void = onNotSent) => {
    if (enter && isSame(enter)) enter.next.push({ run, lost });
    else run();
  };

  return {
    inOrder,
    /** `put` sends a message and says whether it could. One that has to wait counts as sent,
     *  and its delivery hears it if it does not go after all. */
    message: (put: () => boolean, delivery: Delivery): boolean => {
      if (!enter || !link()?.isOpen()) return put();
      inOrder(
        () => {
          if (!put()) delivery.onLost();
        },
        () => {
          onNotSent();
          delivery.onLost();
        },
      );
      return true;
    },
    /** Sends the Enter of what was just pasted, and then what came meanwhile. */
    enterLater: (delivery: Delivery) => {
      const to = link()!;
      const behind = { link: to, gaps: gaps(), next: [] as Waiting[] };
      enter = behind;
      window.setTimeout(() => {
        if (enter === behind) enter = null;
        // Never on another connection: what it would send is not known.
        const isThere = isSame(behind);
        if (!isThere || !to.sendConfirmed(new TextEncoder().encode("\r"), delivery)) delivery.onLost();
        // One that is a message of several lines makes the rest wait again.
        for (const { run, lost } of behind.next) {
          if (isThere) inOrder(run, lost);
          else lost();
        }
      }, SUBMIT_AFTER_PASTE_MS);
    },
  };
}
