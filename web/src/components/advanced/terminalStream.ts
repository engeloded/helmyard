// The protocol of the terminal in SessionBay's own view: the page's end of
// internal/api/terminal_stream.go. The WebSocket is that of tmux's view, with the same
// subprotocols and ?view=own. Only a SessionBay that names "own" in getTerminalViews has it.
//
// The daemon sends a snapshot as a text header followed by binary messages of `bytes` bytes in
// all, every other binary message as output, and "pong". The page acks what its terminal has
// taken: without that the daemon sends no more than its window, and the program goes on.
//
// Connection, pings and reconnects are those of terminalLink. After a reconnect the daemon
// begins with a snapshot again, which has the last lines of the history only.

import type { TerminalView } from "@/api/types";
import { createTerminalLink, type Delivery, type TerminalLink, type TerminalLinkState } from "./terminalLink";
import type { TerminalRefusal } from "./terminalRefusal";

export type { TerminalView };

export type StreamDaemonMessage =
  | { type: "snapshot"; cols: number; rows: number; all_history: boolean; bytes: number }
  | { type: "pong" };

/** The text messages of the page. Input goes as binary messages. */
export type StreamPageMessage =
  /** With submit, the daemon presses Enter a moment later, where it pasted. */
  | { type: "paste"; text: string; submit?: boolean }
  | { type: "resize"; cols: number; rows: number; claim: boolean }
  | { type: "history" }
  | { type: "refresh" }
  | { type: "ack"; bytes: number }
  | { type: "ping" };

/** The whole terminal anew: give it the size cols x rows, then write data, which begins with a
 *  reset. */
export interface TerminalSnapshot {
  cols: number;
  rows: number;
  allHistory: boolean;
  data: Uint8Array;
}

/** More than the daemon takes in one message, so it would end the connection. */
const MAX_MESSAGE_BYTES = 1 << 20;
/** While a snapshot is on its way, the answer to a ping can be behind all of it that the
 *  network has not brought yet. */
const SNAPSHOT_REPLY_TIMEOUT_MS = 30_000;
const REPLY_TIMEOUT_MS = 5_000;

/** The address of the own view: `base` is terminalUrl of the session. */
export function terminalStreamUrl(base: string, size: { cols: number; rows: number }, viewer: string, idleMs: number): string {
  const url = new URL(base);
  url.searchParams.set("view", "own");
  url.searchParams.set("cols", String(size.cols));
  url.searchParams.set("rows", String(size.rows));
  url.searchParams.set("viewer", viewer);
  url.searchParams.set("idle_ms", String(Math.round(idleMs)));
  return url.toString();
}

interface TerminalStreamEvents {
  /** Call `taken` once the terminal has parsed the data, as in the callback of xterm's write. */
  onSnapshot: (snapshot: TerminalSnapshot, taken: () => void) => void;
  onOutput: (output: Uint8Array, taken: () => void) => void;
  /** What came is not this protocol: the daemon has only tmux's view. The link has ended. */
  onOldView: () => void;
}

export interface TerminalStreamOptions extends TerminalStreamEvents {
  openSocket: () => WebSocket;
  findRefusal: () => Promise<TerminalRefusal | null>;
  onState: (state: TerminalLinkState) => void;
  onOpen: () => void;
  onRefused: (refusal: TerminalRefusal) => void;
  onInputLost: () => void;
}

/** A terminal in the own view, kept connected. What is asked of it without a connection is
 *  dropped, and it says false. */
export interface TerminalStream {
  connect: () => void;
  reconnect: () => void;
  isOpen: () => boolean;
  /** `typed` is input by the user, which is to be missed if the connection ends. */
  sendInput: (input: Uint8Array, typed: boolean) => boolean;
  /** With a delivery the text is a message to submit, and the delivery hears what became of
   *  it. Without one it is input like any typed. False also for a text that is too long. */
  paste: (text: string, delivery?: Delivery) => boolean;
  /** With claim, the session's window takes this size from now on. */
  resize: (cols: number, rows: number, claim: boolean) => boolean;
  /** Asks for a snapshot with all of the history, as all later ones of the connection have. */
  loadHistory: () => boolean;
  refresh: () => boolean;
  /** The connection itself, for what both views do alike. */
  link: TerminalLink;
  dispose: () => void;
}

export function createTerminalStream(options: TerminalStreamOptions): TerminalStream {
  // Counts the connections: an ack belongs to the one that brought the data.
  let connection = 0;
  // Whether this connection has begun as the protocol does.
  let isBegun = false;
  let header: Extract<StreamDaemonMessage, { type: "snapshot" }> | null = null;
  let parts: Uint8Array[] = [];
  let collected = 0;

  const reset = () => {
    connection++;
    isBegun = false;
    header = null;
    parts = [];
    collected = 0;
  };

  const takenOf = (bytes: number) => {
    const from = connection;
    let isDone = false;
    return () => {
      if (isDone || from !== connection) return;
      isDone = true;
      send({ type: "ack", bytes });
    };
  };

  const onText = (text: string) => {
    let message: StreamDaemonMessage;
    try {
      message = JSON.parse(text) as StreamDaemonMessage;
    } catch {
      return true;
    }
    if (message.type === "pong") return false;
    if (message.type === "snapshot") {
      isBegun = true;
      header = message;
      parts = [];
      collected = 0;
    }
    return true;
  };

  const onBinary = (bytes: Uint8Array) => {
    if (!isBegun) {
      link.dispose();
      options.onOldView();
      return;
    }
    if (!header) return options.onOutput(bytes, takenOf(bytes.length));
    parts.push(bytes);
    collected += bytes.length;
    if (collected < header.bytes) return;
    const data = new Uint8Array(collected);
    let at = 0;
    for (const part of parts) {
      data.set(part, at);
      at += part.length;
    }
    const { cols, rows, all_history: allHistory } = header;
    header = null;
    parts = [];
    options.onSnapshot({ cols, rows, allHistory, data }, takenOf(data.length));
  };

  const link = createTerminalLink({
    openSocket: () => {
      reset();
      return options.openSocket();
    },
    findRefusal: options.findRefusal,
    onState: options.onState,
    onOpen: options.onOpen,
    onText,
    replyTimeout: () => (header ? SNAPSHOT_REPLY_TIMEOUT_MS : REPLY_TIMEOUT_MS),
    onOutput: onBinary,
    onRefused: options.onRefused,
    onInputLost: options.onInputLost,
  });

  const send = (message: StreamPageMessage) => link.sendControl(message);

  return {
    connect: link.connect,
    reconnect: link.reconnect,
    isOpen: link.isOpen,
    sendInput: link.sendInput,
    paste: (text, delivery) => {
      const message: StreamPageMessage = { type: "paste", text, ...(delivery && { submit: true }) };
      if (new TextEncoder().encode(JSON.stringify(message)).length > MAX_MESSAGE_BYTES) return false;
      return delivery ? link.sendConfirmed(message, delivery) : link.sendControl(message, true);
    },
    resize: (cols, rows, claim) => send({ type: "resize", cols, rows, claim }),
    loadHistory: () => send({ type: "history" }),
    refresh: () => send({ type: "refresh" }),
    link,
    dispose: link.dispose,
  };
}
