const FIRST_DELAY_MS = 500;
const LONGEST_DELAY_MS = 15_000;
/** Gives up after about five minutes. */
const MAX_ATTEMPTS = 25;

export interface ReconnectBackoff {
  /** How long to wait before the next attempt, or null once it is time to give up. */
  next: () => number | null;
  /** Starts over, after a connection that lasted or when there is a new reason for hope. */
  reset: () => void;
}

export function createReconnectBackoff(): ReconnectBackoff {
  let attempts = 0;
  return {
    next: () => {
      if (attempts === MAX_ATTEMPTS) return null;
      const delay = Math.min(FIRST_DELAY_MS * 2 ** attempts, LONGEST_DELAY_MS);
      attempts += 1;
      return delay;
    },
    reset: () => {
      attempts = 0;
    },
  };
}
