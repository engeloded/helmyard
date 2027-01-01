import { onBack } from "@/lib/networkBack";
import { createReconnectBackoff } from "./reconnectBackoff";
import { TERMINAL_ENDED, type TerminalRefusal } from "./terminalRefusal";

/** The daemon's close code for a session whose tmux has ended (wsCloseNoTmux). */
const CLOSE_TMUX_ENDED = 4001;

const CONNECT_TIMEOUT_MS = 10_000;
/** How long a connection may be silent before the page asks whether it still works. */
const PING_AFTER_MS = 10_000;
const REPLY_TIMEOUT_MS = 5_000;
/** How often to try again after a refusal that may pass. */
const REFUSED_RETRY_MS = 15_000;
/** Longer input goes in parts, each with a ping. Their answers show that a slow network still
 *  gets on with it. */
const PART_BYTES = 8 * 1024;
/** A connection that ends sooner does not count as a success: the waits go on growing. */
const LASTING_MS = 10_000;

const PING = JSON.stringify({ type: "ping" });

export type TerminalLinkState =
  | { phase: "connecting" | "connected" | "reconnecting" }
  | { phase: "stopped"; text: string };

interface TerminalLinkOptions {
  /** Opens a socket for the terminal's size of now. */
  openSocket: () => WebSocket;
  /** Why the daemon refuses this terminal, or null if it does not or cannot be reached. */
  findRefusal: () => Promise<TerminalRefusal | null>;
  onState: (state: TerminalLinkState) => void;
  onOpen: () => void;
  onOutput: (output: Uint8Array) => void;
  /** A text message that is not the answer to a ping: it says true for those. */
  onText?: (message: string) => boolean;
  /** How long an answer to a ping can take now, where that is longer than usual. */
  replyTimeout?: () => number;
  onRefused: (refusal: TerminalRefusal) => void;
  /** The connection ended before the daemon had answered for all typed input. */
  onInputLost: () => void;
}

/** Tells what became of a message. One of them is called, once. */
export interface Delivery {
  /** The terminal has it. */
  onArrived: () => void;
  /** The connection ended before that was known. Of several messages the last one hears it first,
   *  so that each can be put back before those after it. */
  onLost: () => void;
}

export interface TerminalLink {
  connect: () => void;
  /** Connects anew now, also after it stopped, if it was to connect at all. */
  reconnect: () => void;
  isOpen: () => boolean;
  /** Tells the daemon something. Like all that is sent, it is false if there is no connection:
   *  nothing is kept to be sent later. */
  sendControl: (message: object, typed?: boolean) => boolean;
  /** `typed` is input by the user, which is to be missed if the connection ends. */
  sendInput: (input: Uint8Array, typed: boolean) => boolean;
  /** Sends input, or a message that brings some, and tells what became of it. */
  sendConfirmed: (input: Uint8Array | object, delivery: Delivery) => boolean;
  /** Ends the connection, once the answers are there that a delivery still waits for. */
  dispose: () => void;
}

/**
 * Keeps a terminal connected. A lost connection comes back by itself: at once when the page is
 * shown or the network returns, otherwise after growing waits, until it gives up. A hidden page
 * does not try. When the daemon refuses, it says why, and tries again now and then if that may pass.
 */
export function createTerminalLink(options: TerminalLinkOptions): TerminalLink {
  const { openSocket, findRefusal, onState, onOpen, onOutput, onText, onRefused, onInputLost } = options;
  const replyTimeout = options.replyTimeout ?? (() => REPLY_TIMEOUT_MS);
  const backoff = createReconnectBackoff();
  // idle: not asked to connect yet. trying: a socket opens, or the daemon is asked why it did not.
  // waiting: for the next attempt, or for the page to be shown.
  let phase: "idle" | "trying" | "open" | "waiting" | "stopped" = "idle";
  let socket: WebSocket | null = null;
  let hasOpened = false;
  let openedAt = 0;
  // Each phase waits for one thing at most.
  let timer: number | undefined;
  // One entry for each ping without an answer yet. The daemon answers in order, and its answer
  // covers the typed input sent before that ping: nothing else says that it has arrived.
  let unanswered: { delivery: Delivery | null; covers: number }[] = [];
  // How much typed input was sent, and how much of it is covered.
  let typedSent = 0;
  let typedCovered = 0;
  // A refusal stays in view while the link tries again.
  let isRefused = false;
  let isDisposed = false;
  // Which answer about a refusal still counts.
  let question: symbol | null = null;

  const wait = (ms: number, then: () => void) => {
    window.clearTimeout(timer);
    timer = window.setTimeout(then, ms);
  };

  /** Lets go of the socket. Its late events are not heard any more. */
  const release = () => {
    window.clearTimeout(timer);
    const old = socket;
    socket = null;
    old?.close();
    const lost = unanswered;
    unanswered = [];
    for (const { delivery } of [...lost].reverse()) delivery?.onLost();
    // Here, as no later connection can answer for what this one was given.
    const isTypedLost = typedSent > typedCovered;
    typedCovered = typedSent;
    if (isTypedLost && !isDisposed) onInputLost();
  };

  const showProgress = () => {
    if (!isRefused) onState({ phase: hasOpened ? "reconnecting" : "connecting" });
  };

  const stop = (refusal: TerminalRefusal) => {
    isRefused = true;
    onState({ phase: "stopped", text: refusal.text });
    onRefused(refusal);
    // Being told that there is no terminal may have ended this link.
    if (isDisposed) return;
    phase = refusal.mayPass ? "waiting" : "stopped";
    if (refusal.mayPass && !document.hidden) wait(REFUSED_RETRY_MS, tryNow);
  };

  const ping = (delivery: Delivery | null = null) => {
    socket?.send(PING);
    unanswered.push({ delivery, covers: typedSent });
    wait(replyTimeout(), () => lose());
  };

  const awaitSilence = () => {
    // A hidden page leaves the connection alone, and its timers are not to be trusted.
    if (document.hidden) window.clearTimeout(timer);
    else if (unanswered.length > 0) wait(replyTimeout(), () => lose());
    else wait(PING_AFTER_MS, () => ping());
  };

  const waitForNextAttempt = () => {
    phase = "waiting";
    if (document.hidden) return;
    const delay = backoff.next();
    if (delay === null) onState({ phase: "stopped", text: "Could not reconnect: nothing answers." });
    else wait(delay, tryNow);
  };

  /** The connection ended, or it was not made. */
  const lose = (code?: number) => {
    const wasOpen = phase === "open";
    if (wasOpen && Date.now() - openedAt >= LASTING_MS) backoff.reset();
    release();
    if (isDisposed) return;
    if (code === CLOSE_TMUX_ENDED) return stop(TERMINAL_ENDED);
    showProgress();
    if (wasOpen || document.hidden) return waitForNextAttempt();
    void askWhy();
  };

  const askWhy = async () => {
    const asking = Symbol();
    question = asking;
    const refusal = await findRefusal();
    if (question !== asking) return;
    if (refusal) return stop(refusal);
    isRefused = false;
    showProgress();
    waitForNextAttempt();
  };

  const tryNow = () => {
    question = null;
    release();
    phase = "trying";
    showProgress();
    let opening: WebSocket;
    try {
      opening = openSocket();
    } catch (error) {
      console.error("Terminal connection:", error);
      return stop({ text: "The browser could not open the connection." });
    }
    opening.binaryType = "arraybuffer";
    socket = opening;
    wait(CONNECT_TIMEOUT_MS, () => lose());
    opening.onopen = () => {
      if (socket !== opening) return;
      phase = "open";
      hasOpened = true;
      isRefused = false;
      openedAt = Date.now();
      onState({ phase: "connected" });
      onOpen();
      awaitSilence();
    };
    opening.onmessage = ({ data }: MessageEvent<ArrayBuffer | string>) => {
      if (socket !== opening) return;
      // Without onText, the daemon's only text message is the answer to a ping.
      if (typeof data === "string" && !onText?.(data)) answered();
      if (isDisposed) return endOnceDelivered();
      if (typeof data !== "string") onOutput(new Uint8Array(data));
      awaitSilence();
    };
    opening.onclose = ({ code }) => {
      if (socket === opening) lose(code);
    };
  };

  const answered = () => {
    const answer = unanswered.shift();
    if (!answer) return;
    typedCovered = Math.max(typedCovered, answer.covers);
    answer.delivery?.onArrived();
    if (!isDisposed) askForTyped();
  };

  /** One ping at a time asks for what was typed, so that a loss is soon known. */
  const askForTyped = () => {
    if (unanswered.length === 0 && typedSent > typedCovered) ping();
  };

  /** After dispose, a delivery has as long as any answer. */
  const isAwaited = () => unanswered.some(({ delivery }) => delivery);

  const endOnceDelivered = () => {
    if (!isOpen() || !isAwaited()) release();
  };

  const connect = () => {
    backoff.reset();
    tryNow();
  };

  /** There may be a network again, or a user who looks. */
  const wake = () => {
    if (document.hidden) return;
    if (phase === "open") ping();
    else if (phase === "waiting") connect();
  };
  const onVisibilityChange = () => {
    if (!document.hidden) return wake();
    if (phase === "open") return awaitSilence();
    if (phase !== "trying" && phase !== "waiting") return;
    question = null;
    release();
    phase = "waiting";
  };
  document.addEventListener("visibilitychange", onVisibilityChange);
  const stopHearing = onBack(wake);

  const isOpen = () => socket?.readyState === WebSocket.OPEN;

  const sendInput = (input: Uint8Array, typed: boolean) => {
    if (!socket || !isOpen()) return false;
    // The parts are copies: the browser takes only bytes whose buffer is not shared.
    for (let start = 0; start < input.length; start += PART_BYTES) {
      socket.send(input.slice(start, start + PART_BYTES));
      if (input.length > PART_BYTES) ping();
    }
    if (typed) noteTyped();
    return true;
  };

  const noteTyped = () => {
    typedSent++;
    askForTyped();
  };

  const sendControl = (message: object, typed = false) => {
    if (!socket || !isOpen()) return false;
    socket.send(JSON.stringify(message));
    if (typed) noteTyped();
    return true;
  };

  return {
    connect,
    reconnect: () => {
      if (phase === "idle") return;
      isRefused = false;
      connect();
    },
    isOpen,
    sendControl,
    sendInput,
    sendConfirmed: (input, delivery) => {
      if (!(input instanceof Uint8Array ? sendInput(input, false) : sendControl(input))) return false;
      ping(delivery);
      return true;
    },
    dispose: () => {
      isDisposed = true;
      question = null;
      phase = "stopped";
      document.removeEventListener("visibilitychange", onVisibilityChange);
      stopHearing();
      window.clearTimeout(timer);
      if (isAwaited()) wait(REPLY_TIMEOUT_MS, release);
      endOnceDelivered();
    },
  };
}
