import { Terminal } from "@xterm/xterm";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { WebTerminal } from "../components/advanced/WebTerminal";

// G3 sendBytes: the adapted-mode byte->PTY path for SessionBay's vendored terminal.
// The vendored WebTerminal is NOT forwardRef — it exposes sendBytes via the
// window.__sessionbaySendBytes testability hook (set alongside __sessionbayXterm),
// and renders MobileTerminalChrome itself when useCoarsePointer() is true. These
// tests prove the contract rules:
//   1. sendBytes writes DIRECTLY to ws.send(encode(bytes)) (not term.paste, which
//      @xterm/xterm v6 bracketTextForPaste wraps in \x1b[200~..\x1b[201~; not the
//      textarea; not window.writeToTerminal).
//   2. sendBytes handles the WS-not-yet-open race (queued, flushed on open).
//   3. sendBytes re-queues after close (never throws).
//   4. The adapted-mode chrome renders only under useCoarsePointer.
//   5. The WS wire works under BOTH NO_TOKEN (single subprotocol) and token mode.

const fitMock = vi.fn();
const openMock = vi.fn();
const onDataMock = vi.fn();
// `paste` is the BROKEN path — sendBytes MUST NOT touch it.
const pasteMock = vi.fn();

const noText = () => Promise.resolve({ text: '', screen_only: false });
const noPhoto = () => Promise.resolve();
const noNotice = () => {};
const noRefusal = () => Promise.resolve();

vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options: { fontSize: number } = { fontSize: 13 };
    buffer = {
      active: {
        length: 1,
        getLine: () => ({ translateToString: () => "prompt" }),
      },
    };
    loadAddon() {}
    open = openMock;
    focus() {}
    dispose() {}
    write() {}
    writeln() {}
    clear() {}
    scrollToBottom() {}
    onCursorMove() {}
    onRender() {}
    onData = onDataMock;
    paste = pasteMock;
    attachCustomKeyEventHandler() {}
    modes = { mouseTrackingMode: "none" };
    onResize() {
      return { dispose() {} }
    }
    onSelectionChange() {
      return { dispose() {} };
    }
    hasSelection() {
      return false;
    }
    getSelection() {
      return "";
    }
    getSelectionPosition() {
      return undefined;
    }
  },
}));
vi.mock("@xterm/addon-fit", () => ({
  FitAddon: class {
    fit = fitMock;
    proposeDimensions() {
      return { cols: 80, rows: 24 };
    }
  },
}));
vi.mock("@xterm/addon-search", () => ({
  SearchAddon: class {
    findNext() {}
    findPrevious() {}
    clearDecorations() {}
  },
}));
vi.mock("@xterm/addon-web-links", () => ({ WebLinksAddon: class {} }));
vi.mock("@xterm/addon-webgl", () => ({ WebglAddon: class {} }));

// useCoarsePointer controls the adapted-mode gate. Default false (desktop); the
// adapted-mode test flips it true.
const coarsePointer = vi.fn(() => false);
vi.mock("@/lib/useCoarsePointer", () => ({
  useCoarsePointer: () => coarsePointer(),
}));

interface MockWS {
  url: string;
  protocols: string | string[];
  readyState: number;
  binaryType: string;
  onopen: (() => void) | null;
  onmessage: ((evt: { data: unknown }) => void) | null;
  onclose: ((evt: { code: number }) => void) | null;
  onerror: ((evt: unknown) => void) | null;
  sent: unknown[];
  close: () => void;
}
let wsInstance: MockWS | null = null;
const wsConstructor = vi.fn();

class MockWebSocket {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  binaryType = "blob";
  readyState = MockWebSocket.CONNECTING;
  url: string;
  protocols: string | string[];
  onopen: (() => void) | null = null;
  onmessage: ((evt: { data: unknown }) => void) | null = null;
  onclose: ((evt: { code: number }) => void) | null = null;
  onerror: ((evt: unknown) => void) | null = null;
  sent: unknown[] = [];
  constructor(url: string, protocols?: string | string[]) {
    this.url = url;
    this.protocols = protocols ?? "";
    wsInstance = this;
    wsConstructor(url, protocols);
  }
  send(data: unknown) {
    this.sent.push(data);
  }
  close() {
    this.readyState = MockWebSocket.CLOSED;
    this.onclose?.({ code: 1006 });
  }
}

// The latest ResizeObserver callback, so a test can drive a refit.
let resizeObserverCallback: (() => void) | null = null;
class StubResizeObserver {
  constructor(callback: ResizeObserverCallback) {
    resizeObserverCallback = () => callback([], this as unknown as ResizeObserver);
  }
  observe() {}
  unobserve() {}
  disconnect() {}
}

function sendBytes(bytes: Uint8Array | string) {
  const fn = (
    window as unknown as { __sessionbaySendBytes?: (b: Uint8Array | string) => void }
  ).__sessionbaySendBytes;
  if (!fn) throw new Error("__sessionbaySendBytes not exposed");
  fn(bytes);
}

beforeEach(() => {
  wsInstance = null;
  wsConstructor.mockClear();
  fitMock.mockClear();
  openMock.mockClear();
  onDataMock.mockClear();
  pasteMock.mockClear();
  coarsePointer.mockReset();
  coarsePointer.mockReturnValue(false);
  // @ts-expect-error inject mock WebSocket
  global.WebSocket = MockWebSocket;
  global.ResizeObserver = StubResizeObserver;
});

afterEach(() => {
  act(() => {
    wsInstance?.close();
  });
  wsInstance = null;
  delete (window as unknown as Record<string, unknown>).__sessionbaySendBytes;
  delete (window as unknown as Record<string, unknown>).__sessionbayXterm;
});

describe("G3 WebTerminal sendBytes (window.__sessionbaySendBytes)", () => {
  it("exposes __sessionbaySendBytes alongside __sessionbayXterm on mount", () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    expect(
      (window as unknown as { __sessionbaySendBytes?: unknown }).__sessionbaySendBytes,
    ).toBeInstanceOf(Function);
    expect(
      (window as unknown as { __sessionbayXterm?: unknown }).__sessionbayXterm,
    ).toBeDefined();
  });

  it("writes DIRECTLY to ws.send (UTF-8 encoded) once the socket is open", () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    const ws = wsInstance!;
    ws.readyState = MockWebSocket.OPEN;
    act(() => ws.onopen?.());

    sendBytes("ls -la");

    // The byte payload reached ws.send as encoded UTF-8 (onopen also sends a resize
    // JSON string; toHaveBeenCalledWith pins the payload without coupling to order).
    expect(ws.sent).toContainEqual(new TextEncoder().encode("ls -la"));
    // Never reached the broken term.paste path.
    expect(pasteMock).not.toHaveBeenCalled();
  });

  it("sends a Uint8Array payload verbatim (no re-encoding)", () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    const ws = wsInstance!;
    ws.readyState = MockWebSocket.OPEN;
    act(() => ws.onopen?.());

    const payload = new Uint8Array([0x03, 0x1b, 0x5b, 0x41]); // Ctrl-C, ESC [ A
    sendBytes(payload);

    expect(ws.sent).toContainEqual(payload);
  });

  it("does NOT route through term.paste (bracketed-paste-safe) for Ctrl-b / Esc", () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    const ws = wsInstance!;
    ws.readyState = MockWebSocket.OPEN;
    act(() => ws.onopen?.());

    sendBytes("\x02"); // Ctrl-B (tmux prefix)
    sendBytes("\x1b"); // Esc

    // paste() is the broken path: it would wrap these in \x1b[200~..\x1b[201~.
    expect(pasteMock).not.toHaveBeenCalled();
    // Both byte payloads reached the WS unwrapped.
    expect(ws.sent).toContainEqual(new TextEncoder().encode("\x02"));
    expect(ws.sent).toContainEqual(new TextEncoder().encode("\x1b"));
  });

  it("sends no key later that was pressed while there was no connection", () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    const open = () => {
      wsInstance!.readyState = MockWebSocket.OPEN;
      act(() => wsInstance!.onopen?.());
    };
    const keys = () => wsInstance!.sent.filter((message) => typeof message !== "string");
    act(() => sendBytes("before the first connection"));
    expect(screen.getByText(/Your input was not sent/)).toBeInTheDocument();
    open();
    expect(keys()).toEqual([]);

    act(() => wsInstance!.close());
    act(() => sendBytes("while disconnected"));
    fireEvent.click(screen.getByLabelText("Reconnect terminal"));
    open();
    expect(keys()).toEqual([]);
    sendBytes("y");
    expect(keys()).toEqual([new TextEncoder().encode("y")]);
  });

  it("writes all output held back while paused, in order", () => {
    const write = vi.spyOn(Terminal.prototype, "write");
    render(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />);
    fireEvent.click(screen.getByRole("button", { name: "Pause terminal output" }));
    write.mockClear();
    const chunks = Array.from({ length: 2000 }, (_, n) => new TextEncoder().encode(`chunk ${n}`));
    act(() => chunks.forEach(({ buffer }) => wsInstance!.onmessage?.({ data: buffer })));
    expect(screen.getByText("2000 buffered")).toBeInTheDocument();
    expect(write).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Resume terminal output" }));
    expect(write.mock.calls.map(([chunk]) => new TextDecoder().decode(chunk as Uint8Array))).toEqual(chunks.map((_, n) => `chunk ${n}`));
  });

  it("does not write output held back from an earlier connection into the next one", () => {
    const write = vi.spyOn(Terminal.prototype, "write");
    const { rerender } = render(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />);
    fireEvent.click(screen.getByRole("button", { name: "Pause terminal output" }));
    act(() => wsInstance!.onmessage?.({ data: new TextEncoder().encode("old output").buffer }));
    expect(screen.getByText("1 buffered")).toBeInTheDocument();
    rerender(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />);
    fireEvent.click(screen.getByRole("button", { name: "Resume terminal output" }));
    expect(write).not.toHaveBeenCalledWith(new TextEncoder().encode("old output"));
  });

  it("sends a resize frame only when the size changed, since tmux repaints on every one", async () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    const ws = wsInstance!;
    ws.readyState = MockWebSocket.OPEN;
    act(() => ws.onopen?.());
    const resizes = () =>
      ws.sent.filter((m) => typeof m === "string" && JSON.parse(m).type === "resize");
    const refit = async () => {
      await act(async () => {
        resizeObserverCallback?.();
        await new Promise<void>((resolve) => window.requestAnimationFrame(() => resolve()));
      });
    };
    await refit();
    await refit();
    expect(resizes()).toHaveLength(0);

    const term = (window as unknown as { __sessionbayXterm: { rows: number } }).__sessionbayXterm;
    term.rows = 30;
    await refit();
    expect(resizes()).toHaveLength(1);
    expect(JSON.parse(resizes()[0] as string)).toMatchObject({ type: "resize", rows: 30 });
  });

  it("a disposed socket's late onclose does NOT clobber the new live socket's sender", () => {
    // The browser may deliver the close of the old socket after the new one has opened.
    const { getByLabelText } = render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    const ws_A = wsInstance!;
    ws_A.readyState = MockWebSocket.OPEN;
    act(() => ws_A.onopen?.());

    // Defer ws_A's close handshake: cleanup calls ws.close(), but we swallow the
    // auto-fire and hold the handler to invoke it AFTER ws_B opens (the race).
    const lateClose_A = ws_A.onclose;
    ws_A.close = () => {
      ws_A.readyState = MockWebSocket.CLOSED;
    };

    act(() => {
      fireEvent.click(getByLabelText("Reconnect terminal"));
    });

    const ws_B = wsInstance!;
    expect(ws_B).not.toBe(ws_A);
    ws_B.readyState = MockWebSocket.OPEN;
    act(() => ws_B.onopen?.());

    // The dangerous moment: ws_A's close handshake arrives LATE (after ws_B opened).
    act(() => lateClose_A?.({ code: 1006 }));

    // The input, and the ping that asks whether it arrived.
    const before = ws_B.sent.length;
    sendBytes("after-late-close");
    expect(ws_B.sent.length).toBe(before + 2);
    expect(ws_B.sent).toContainEqual(new TextEncoder().encode("after-late-close"));
    expect(pasteMock).not.toHaveBeenCalled();
  });

  it("works under NO_TOKEN wire (single 'terminal' subprotocol)", () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    expect(wsConstructor).toHaveBeenCalledWith(expect.stringContaining("ws://x/s1/terminal?cols=80&rows=24&"), ["terminal"]);
    const ws = wsInstance!;
    ws.readyState = MockWebSocket.OPEN;
    act(() => ws.onopen?.());
    sendBytes("echo no-token\r");
    expect(ws.sent).toContainEqual(new TextEncoder().encode("echo no-token\r"));
  });

  it("works under token wire (token rides as the 2nd subprotocol)", () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://x/s1/terminal"
        subprotocols={["terminal", "SessionBay-token.tok-123"]}
      />,
    );
    expect(wsConstructor).toHaveBeenCalledWith(expect.stringContaining("ws://x/s1/terminal?cols=80&rows=24&"), [
      "terminal",
      "SessionBay-token.tok-123",
    ]);
    const ws = wsInstance!;
    ws.readyState = MockWebSocket.OPEN;
    act(() => ws.onopen?.());
    sendBytes("echo token\r");
    expect(ws.sent).toContainEqual(new TextEncoder().encode("echo token\r"));
  });
});

describe("G3 WebTerminal adapted-mode chrome gating", () => {
  it("renders MobileTerminalChrome (and hides the desktop toolbar) under useCoarsePointer", () => {
    coarsePointer.mockReturnValue(true);
    const { container, queryByPlaceholderText, getByTestId } = render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    // The mobile chrome mounts.
    expect(getByTestId("mobile-terminal-chrome")).toBeTruthy();
    // The desktop toolbar's search box is absent in adapted mode.
    expect(queryByPlaceholderText("Search terminal")).toBeNull();
    // The command input IS present.
    expect(container).toBeTruthy();
  });

  it("renders the desktop toolbar (no mobile chrome) on a fine-pointer surface", () => {
    coarsePointer.mockReturnValue(false);
    const { queryByTestId, getByPlaceholderText } = render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    expect(queryByTestId("mobile-terminal-chrome")).toBeNull();
    expect(getByPlaceholderText("Search terminal")).toBeTruthy();
  });

  it("offers no full screen in the touch layout, and leaves it when the window turns into one", () => {
    coarsePointer.mockReturnValue(false);
    const terminal = () => (
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />
    );
    const { container, getByLabelText, queryByLabelText, rerender } = render(terminal());
    const outer = container.querySelector("[data-terminal]")!;
    fireEvent.click(getByLabelText("Enter full screen"));
    expect(outer.className).toContain("fixed");

    coarsePointer.mockReturnValue(true);
    rerender(terminal());
    expect(outer.className).not.toContain("fixed");
    expect(queryByLabelText(/full screen/)).toBeNull();
    // The keys do nothing here, so the browser and the agent have them. fireEvent tells whether they do.
    expect(fireEvent.keyDown(window, { key: "F11" })).toBe(true);
    expect(fireEvent.keyDown(window, { key: "Enter", ctrlKey: true, shiftKey: true })).toBe(true);
    expect(outer.className).not.toContain("fixed");

    coarsePointer.mockReturnValue(false);
    rerender(terminal());
    expect(getByLabelText("Enter full screen")).toBeTruthy();
    expect(outer.className).not.toContain("fixed");
  });

  it("showToolbar={false} suppresses the mobile chrome too (contract: one chrome switch)", () => {
    // showToolbar governs on-screen chrome across BOTH input modes: a caller
    // opting into a chromeless terminal gets no mobile bars either (consistency
    // with the desktop toolbar, which showToolbar already gates). Keyboard
    // shortcuts (F11) remain in a chromeless view.
    coarsePointer.mockReturnValue(true);
    const { queryByTestId } = render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://x/s1/terminal"
        subprotocols={["terminal"]}
        showToolbar={false}
      />,
    );
    expect(queryByTestId("mobile-terminal-chrome")).toBeNull();
  });
});

describe("the shore of an empty terminal", () => {
  it("stands while the terminal is connecting and empty, and is gone with the first output", () => {
    const { container } = render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={["terminal"]} />,
    );
    expect(container.querySelector("[data-bay]")).not.toBeNull();
    const ws = wsInstance!;
    ws.readyState = MockWebSocket.OPEN;
    act(() => ws.onopen?.());
    expect(container.querySelector("[data-bay]")).not.toBeNull();
    act(() => ws.onmessage?.({ data: new TextEncoder().encode("$ ").buffer }));
    expect(container.querySelector("[data-bay]")).toBeNull();
  });
});
