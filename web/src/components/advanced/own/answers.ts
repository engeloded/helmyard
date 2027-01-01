// tmux has answered a program that asks its terminal something. What the terminal of the page
// would answer too must not reach the program, so these questions are swallowed here.

import type { Terminal } from "@xterm/xterm";

export function dropAnswers(term: Terminal): () => void {
  const { parser } = term;
  const swallow = () => true;
  const handlers = [
    // Status and cursor position (DSR, CPR).
    parser.registerCsiHandler({ final: "n" }, swallow),
    parser.registerCsiHandler({ prefix: "?", final: "n" }, swallow),
    // Device attributes.
    parser.registerCsiHandler({ final: "c" }, swallow),
    parser.registerCsiHandler({ prefix: ">", final: "c" }, swallow),
    parser.registerCsiHandler({ prefix: "=", final: "c" }, swallow),
    // The state of a mode (DECRQM) and of a setting (DECRQSS).
    parser.registerCsiHandler({ intermediates: "$", final: "p" }, swallow),
    parser.registerCsiHandler({ prefix: "?", intermediates: "$", final: "p" }, swallow),
    parser.registerDcsHandler({ intermediates: "$", final: "q" }, swallow),
    // A question for a colour has a "?"; setting one does not, and is left to xterm.
    ...[4, 10, 11, 12].map((ident) => parser.registerOscHandler(ident, (data) => data.includes("?"))),
  ];
  return () => handlers.forEach((handler) => handler.dispose());
}
