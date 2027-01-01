import type { ReactNode } from "react";
import type { TerminalText } from "@/api/types";
import type { TerminalNotice } from "./terminalCopyPaste";
import type { TerminalView } from "./terminalStream";
import type { TerminalAgent } from "./own/usePhoneKeys";
import type { LoadConversation } from "./own/useConversation";

export interface WebTerminalProps {
  className?: string;
  /** Absolute ws:/wss: URL of the terminal bridge. Required — this component
   *  never fakes a shell (the honest no-terminal state is the consumer's job,
   *  rendered BEFORE this component mounts). */
  connectUrl: string;
  /** Subprotocols to send on the WS handshake: the daemon's terminal speaks "terminal". */
  subprotocols?: string[];
  /** Optional welcome banner written once on mount (CRLF-terminated). */
  welcomeMessage?: string;
  /** Asks the daemon whether it would admit a connection. Rejects with its APIError if not. */
  checkTerminal: () => Promise<void>;
  /** Called each time the daemon says that it has no terminal for this session. */
  onNoTerminal: () => void;
  /** Show the toolbar (search, font zoom, pause, download, clear, reconnect). */
  showToolbar?: boolean;
  /** xterm scrollback line count. Defaults to 5000. */
  scrollback?: number;
  /** Reads the terminal's text with its scrollback, for the view to select and copy from. */
  loadText: () => Promise<TerminalText>;
  /** Gives the session one photo. It must reach that session also after the user left its page. */
  sendPhoto: (photo: Blob) => Promise<void>;
  /** Tells how photos ended after this terminal has gone from the page. */
  onLateNotice: (notice: TerminalNotice) => void;
  /** Called when the maximize toggle fires (Ctrl+Shift+Enter). The consumer
   *  owns the layout flip; this component just reports the intent. */
  onMaximizeToggle?: () => void;
  /** The page's own controls among the keys of a touch screen. */
  touchBack?: ReactNode;
  touchControl?: ReactNode;
  /** What the page says over the terminal, without a change of its size. */
  overlay?: ReactNode;
  /** The views that the session's SessionBay can give. Without it there is tmux's only. */
  getViews?: () => Promise<TerminalView[]>;
  /** Reads the session's conversation, for an agent: the own view jumps between the user's
   *  messages. Without it, between the commands of a shell that marks them. */
  loadConversation?: LoadConversation;
  /** Opens a file of the session in the editor, where there is one: the own view then makes file
   *  names links. `folder` is what relative names start at. */
  files?: { folder: string; open: (path: string, line?: number) => void };
  /** What runs in the terminal, for the keys of a touch screen in the own view. */
  agent?: TerminalAgent;
}
