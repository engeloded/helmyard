import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Delivery } from "@/components/advanced/terminalLink";
import { MobileTerminalChrome as Chrome, type MobileTerminalChromeProps } from "@/components/advanced/MobileTerminalChrome";

// MobileTerminalChrome is presentation-only: it derives bytes from terminalKeys.ts
// and forwards them through the supplied sendBytes callback. These tests cover the
// command-bar send, the special-keys bar, and the Ctrl/Alt latch composition.

/** With a connection that takes every line, unless the test gives another one. */
const MobileTerminalChrome = (props: Omit<MobileTerminalChromeProps, "sendLine" | "draftKey" | "onReturned"> & Partial<MobileTerminalChromeProps>) => (
  <Chrome
    draftKey={draftKey}
    onReturned={onReturned}
    sendLine={(line) => {
      props.sendBytes(`${line}\r`);
      return true;
    }}
    {...props}
  />
);

const onReturned = vi.fn();
// The drafts live as long as the page, so each test has a terminal of its own.
let draftKey = "";
let terminals = 0;
beforeEach(() => {
  terminals += 1;
  draftKey = `s${terminals}`;
  onReturned.mockReset();
});

describe("MobileTerminalChrome", () => {
  it("renders the command-input bar and the special-keys bar", () => {
    render(<MobileTerminalChrome sendBytes={vi.fn()} />);
    const input = screen.getByPlaceholderText("Type a command");
    expect(input).toBeInTheDocument();
    expect(input).not.toHaveFocus();
    expect(screen.getByLabelText("Send command to terminal")).toBeInTheDocument();
    expect(screen.getByLabelText("Escape")).toBeInTheDocument();
    expect(screen.getByLabelText("Tab")).toBeInTheDocument();
    expect(screen.getByLabelText("Control C interrupts")).toBeInTheDocument();
    expect(screen.getByLabelText("Arrow up")).toBeInTheDocument();
    expect(screen.getByLabelText("Page down")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Ctrl" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Alt" })).toBeInTheDocument();
  });

  it("sends a command line + \\r via sendBytes on submit", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    fireEvent.change(screen.getByPlaceholderText("Type a command"), {
      target: { value: "ls -la" },
    });
    fireEvent.click(screen.getByLabelText("Send command to terminal"));

    expect(sendBytes).toHaveBeenCalledTimes(1);
    expect(sendBytes).toHaveBeenCalledWith("ls -la\r");
    expect(screen.getByPlaceholderText("Type a command")).toHaveFocus();
  });

  it("sends a command on Enter (form submit)", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByPlaceholderText("Type a command");
    fireEvent.change(input, { target: { value: "pwd" } });
    fireEvent.submit(input.closest("form")!);

    expect(sendBytes).toHaveBeenCalledWith("pwd\r");
  });

  it("sends the exact special-key bytes when a key is tapped", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    fireEvent.click(screen.getByLabelText("Escape"));
    expect(sendBytes).toHaveBeenCalledWith("\x1b");

    fireEvent.click(screen.getByLabelText("Tab"));
    expect(sendBytes).toHaveBeenCalledWith("\t");

    fireEvent.click(screen.getByLabelText("Control C interrupts"));
    expect(sendBytes).toHaveBeenCalledWith("\x03");

    fireEvent.click(screen.getByLabelText("Arrow right"));
    expect(sendBytes).toHaveBeenCalledWith("\x1bOC");
  });

  it("arrow/Home/End send the CSI form under DECCKM-off (normal cursor mode)", () => {
    // Regression for codex A5: a physical keyboard's arrows send SS3 (\x1bO..) when
    // the host enabled application cursor keys (vim/less/tmux) and CSI (\x1b[..) when
    // it did not (the bash-prompt default). The bar must match xterm.js's own
    // mode-dependent emission rather than always sending the SS3 form. cursorKeyMode
    // is the live terminal.modes.applicationCursorKeysMode getter the parent supplies.
    const sendBytes = vi.fn();
    render(
      <MobileTerminalChrome sendBytes={sendBytes} cursorKeyMode={() => false} />,
    );
    fireEvent.click(screen.getByLabelText("Arrow up"));
    fireEvent.click(screen.getByLabelText("Arrow down"));
    fireEvent.click(screen.getByLabelText("Arrow left"));
    fireEvent.click(screen.getByLabelText("Arrow right"));
    fireEvent.click(screen.getByLabelText("Home"));
    fireEvent.click(screen.getByLabelText("End"));
    // DECCKM OFF (bash default): the CSI form a physical keyboard sends.
    expect(sendBytes).toHaveBeenCalledWith("\x1b[A");
    expect(sendBytes).toHaveBeenCalledWith("\x1b[B");
    expect(sendBytes).toHaveBeenCalledWith("\x1b[D");
    expect(sendBytes).toHaveBeenCalledWith("\x1b[C");
    expect(sendBytes).toHaveBeenCalledWith("\x1b[H");
    expect(sendBytes).toHaveBeenCalledWith("\x1b[F");
  });

  it("arrow/Home/End send the SS3 form under DECCKM-on (application cursor mode)", () => {
    const sendBytes = vi.fn();
    render(
      <MobileTerminalChrome sendBytes={sendBytes} cursorKeyMode={() => true} />,
    );
    fireEvent.click(screen.getByLabelText("Arrow up"));
    fireEvent.click(screen.getByLabelText("Arrow down"));
    fireEvent.click(screen.getByLabelText("Home"));
    // DECCKM ON (vim/less/tmux): the SS3 form.
    expect(sendBytes).toHaveBeenCalledWith("\x1bOA");
    expect(sendBytes).toHaveBeenCalledWith("\x1bOB");
    expect(sendBytes).toHaveBeenCalledWith("\x1bOH");
  });

  it("defaults to application cursor mode (SS3) when no cursorKeyMode is supplied", () => {
    // The bar's primary targets (vim/less/tmux) enable DECCKM, so the safe default
    // when the live terminal mode is unknown is application mode (SS3). A chrome
    // mounted without a getter must not emit the normal-mode CSI form.
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);
    fireEvent.click(screen.getByLabelText("Arrow up"));
    expect(sendBytes).toHaveBeenCalledWith("\x1bOA");
  });

  it("mode-independent keys (Esc, PgUp) are unaffected by the cursor mode", () => {
    const sendBytes = vi.fn();
    render(
      <MobileTerminalChrome sendBytes={sendBytes} cursorKeyMode={() => false} />,
    );
    fireEvent.click(screen.getByLabelText("Escape"));
    fireEvent.click(screen.getByLabelText("Page up"));
    // Esc and PgUp have no DECCKM-dependent form; they emit the same bytes in both
    // modes (Esc = \x1b, PgUp = \x1b[5~).
    expect(sendBytes).toHaveBeenCalledWith("\x1b");
    expect(sendBytes).toHaveBeenCalledWith("\x1b[5~");
  });

  it("clears the command input after sending", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByPlaceholderText("Type a command");
    fireEvent.change(input, { target: { value: "echo hi" } });
    fireEvent.click(screen.getByLabelText("Send command to terminal"));

    expect(screen.getByPlaceholderText("Type a command")).toHaveValue("");
  });

  describe("a command that was not sent", () => {
    const box = () => screen.getByLabelText<HTMLInputElement>("Terminal command input");
    const type = (value: string) => fireEvent.change(box(), { target: { value } });
    const send = () => fireEvent.click(screen.getByLabelText("Send command to terminal"));

    it("stays in the box without a connection", () => {
      render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={() => false} />);
      type("deploy it");
      send();
      expect(box()).toHaveValue("deploy it");
    });

    /** Takes every line, and lets the test say what became of it. */
    const connection = () => {
      const deliveries: Delivery[] = [];
      const sendLine = (_line: string, delivery: Delivery) => {
        deliveries.push(delivery);
        return true;
      };
      return { deliveries, sendLine };
    };

    it("returns to the box when the connection was lost on the way, before what was typed since", () => {
      const { deliveries, sendLine } = connection();
      render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={sendLine} />);
      for (const line of ["has arrived", "deploy it", "now"]) {
        type(line);
        send();
      }
      expect(box()).toHaveValue("");
      type("and");
      act(() => deliveries[0].onArrived());
      expect(onReturned).not.toHaveBeenCalled();
      act(() => {
        deliveries[2].onLost();
        deliveries[1].onLost();
      });
      expect(box()).toHaveValue("deploy it now and");
      expect(onReturned).toHaveBeenCalledTimes(1);
    });

    it("is told apart from a later one that arrived first, on another connection", () => {
      const { deliveries, sendLine } = connection();
      const first = render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={sendLine} />);
      type("first");
      send();
      first.unmount();
      render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={sendLine} />);
      type("second");
      send();
      act(() => deliveries[1].onArrived());
      expect(box()).toHaveValue("");
      act(() => deliveries[0].onLost());
      expect(box()).toHaveValue("first");
      expect(onReturned).toHaveBeenCalledTimes(1);
    });

    it("waits for its answer after the box has gone, and is back with a word about it if there was none", () => {
      const { deliveries, sendLine } = connection();
      const first = render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={sendLine} />);
      type("half a comm");
      first.unmount();
      const second = render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={sendLine} />);
      expect(box()).toHaveValue("half a comm");
      send();
      second.unmount();
      deliveries[0].onLost();
      const third = render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={sendLine} />);
      expect(box()).toHaveValue("half a comm");
      expect(onReturned).toHaveBeenCalledTimes(1);
      send();
      third.unmount();
      deliveries[1].onArrived();
      render(<MobileTerminalChrome sendBytes={vi.fn()} />);
      expect(box()).toHaveValue("");
      expect(onReturned).toHaveBeenCalledTimes(1);
    });

    it.each([
      ["is back after the page was discarded before the answer", false, "deploy it"],
      ["is gone after the page was reloaded with the answer there", true, ""],
    ])("%s", async (_name, hasArrived, expected) => {
      const { deliveries, sendLine } = connection();
      const page = render(<MobileTerminalChrome sendBytes={vi.fn()} sendLine={sendLine} />);
      type("deploy it");
      send();
      if (hasArrived) act(() => deliveries[0].onArrived());
      page.unmount();
      vi.resetModules();
      const { getDraft } = await import("@/components/advanced/commandDraft");
      expect(getDraft(draftKey)).toEqual({ text: expected, sending: [], returned: !hasArrived });
    });

    it("belongs to one terminal", () => {
      const first = render(<MobileTerminalChrome sendBytes={vi.fn()} />);
      type("for s1");
      first.unmount();
      render(<MobileTerminalChrome sendBytes={vi.fn()} draftKey="another" />);
      expect(box()).toHaveValue("");
    });
  });

  it("composes Ctrl + letter from the command bar (Ctrl-B tmux prefix)", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    const ctrlButton = screen.getByRole("button", { name: "Ctrl" });
    expect(ctrlButton).toHaveAttribute("aria-pressed", "true");

    const input = screen.getByPlaceholderText("Ctrl+…");
    fireEvent.change(input, { target: { value: "b" } });

    expect(sendBytes).toHaveBeenCalledWith("\x02");
    expect(input).toHaveValue("");
    expect(ctrlButton).toHaveAttribute("aria-pressed", "false");
  });

  it("preserves an unsent command when composing Ctrl + letter mid-command", () => {
    // Regression (codex P2): a user who typed `git status` and then taps Ctrl + b to
    // send a tmux Ctrl-B (e.g. to switch panes) must NOT lose the half-typed line.
    // Only the single modifier char is consumed; the pre-existing buffer is restored.
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByPlaceholderText("Type a command");
    fireEvent.change(input, { target: { value: "git status" } });

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    // Soft keyboard delivers the composed char appended to the existing buffer.
    fireEvent.change(input, { target: { value: "git statusb" } });

    expect(sendBytes).toHaveBeenCalledWith("\x02");
    // The half-typed command survives the compose.
    expect(input).toHaveValue("git status");
    expect(screen.getByRole("button", { name: "Ctrl" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });

  it("composes the inserted char (not the trailing char) for a mid-buffer cursor edit", () => {
    // Regression (codex A2): handleCommandChange picked the composed char with
    // value.slice(-1), correct ONLY for an append-at-end edit. A cursor can sit
    // mid-text on Android/iOS soft keyboards; inserting `b` between `g` and `i`
    // delivered the WRONG byte (Ctrl-S from the trailing `s`, not Ctrl-B) AND
    // corrupted the residual buffer. The fix diffs the prev buffer against the
    // incoming value to find the actually-inserted char, then restores the
    // pre-compose buffer.
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByPlaceholderText("Type a command");
    fireEvent.change(input, { target: { value: "git status" } });

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    // Soft keyboard inserts `b` BETWEEN `g` and `i` (cursor was mid-buffer).
    fireEvent.change(input, { target: { value: "gbit status" } });

    // Ctrl-B (tmux prefix), NOT Ctrl-S (the old slice(-1) bug picked the trailing 's').
    expect(sendBytes).toHaveBeenCalledWith("\x02");
    expect(sendBytes).not.toHaveBeenCalledWith("\x13");
    // The buffer is restored to its pre-compose content — not corrupted.
    expect(input).toHaveValue("git status");
    expect(screen.getByRole("button", { name: "Ctrl" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });

  it("composes the inserted char for a cursor-at-start edit", () => {
    // Companion to the mid-buffer regression: the diff must also find a char
    // inserted at the START of the buffer (prefix=0). Arms Ctrl, types `b` before
    // `git status` → Ctrl-B, buffer restored.
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByPlaceholderText("Type a command");
    fireEvent.change(input, { target: { value: "git status" } });

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    fireEvent.change(input, { target: { value: "bgit status" } });

    expect(sendBytes).toHaveBeenCalledWith("\x02");
    expect(input).toHaveValue("git status");
  });

  it("disarms the latch without composing on a non-insertion change (deletion)", () => {
    // When the change while a latch is armed is NOT a single-char insertion (e.g. a
    // backspace/deletion), the compose intent is ambiguous. Don't guess a byte —
    // disarm and accept the incoming edit as the new buffer (the user's edit stands).
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByPlaceholderText("Type a command");
    fireEvent.change(input, { target: { value: "git status" } });

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    // A backspace while Ctrl is latched — not a single-char insertion.
    fireEvent.change(input, { target: { value: "git statu" } });

    expect(sendBytes).not.toHaveBeenCalled();
    expect(input).toHaveValue("git statu");
    expect(screen.getByRole("button", { name: "Ctrl" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });

  it("preserves an unsent command when submit cancels an armed latch", () => {
    // Companion to the compose-preservation test: arming a latch then hitting Send
    // (no char composed) is a cancel — it must not discard a half-typed line either.
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByPlaceholderText("Type a command");
    fireEvent.change(input, { target: { value: "git status" } });

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    fireEvent.click(screen.getByLabelText("Send command to terminal"));

    // Cancel: nothing sent, latch disarmed, buffer intact.
    expect(sendBytes).not.toHaveBeenCalled();
    expect(input).toHaveValue("git status");
    expect(screen.getByRole("button", { name: "Ctrl" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });

  it("composes Alt + letter from the command bar (ESC-prefixed Meta)", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    fireEvent.click(screen.getByRole("button", { name: "Alt" }));
    const input = screen.getByPlaceholderText("Alt+…");
    fireEvent.change(input, { target: { value: "b" } });

    expect(sendBytes).toHaveBeenCalledWith("\x1bb");
  });

  it("passes Ctrl-latch + non-letter special key through to sendBytes (no silent drop)", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const ctrlButton = screen.getByRole("button", { name: "Ctrl" });

    fireEvent.click(ctrlButton);
    fireEvent.click(screen.getByLabelText("Escape"));
    expect(sendBytes).toHaveBeenCalledWith("\x1b");

    fireEvent.click(ctrlButton);
    fireEvent.click(screen.getByLabelText("Tab"));
    expect(sendBytes).toHaveBeenCalledWith("\t");

    fireEvent.click(ctrlButton);
    fireEvent.click(screen.getByLabelText("Arrow up"));
    expect(sendBytes).toHaveBeenCalledWith("\x1bOA");

    fireEvent.click(ctrlButton);
    fireEvent.click(screen.getByLabelText("End"));
    expect(sendBytes).toHaveBeenCalledWith("\x1bOF");

    fireEvent.click(ctrlButton);
    fireEvent.click(screen.getByLabelText("Hyphen"));
    expect(sendBytes).toHaveBeenCalledWith("-");

    fireEvent.click(ctrlButton);
    fireEvent.click(screen.getByLabelText("Slash"));
    // Ctrl+/ composes to 0x1f (conventional xterm Ctrl-/ = US), NOT a literal slash.
    expect(sendBytes).toHaveBeenCalledWith("\x1f");

    // 6 taps -> 6 sendBytes calls (none silently dropped).
    expect(sendBytes).toHaveBeenCalledTimes(6);
    expect(ctrlButton).toHaveAttribute("aria-pressed", "false");
  });

  it("still composes Ctrl + letter (not passthrough) when the command bar types a letter", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    const input = screen.getByPlaceholderText("Ctrl+…");
    fireEvent.change(input, { target: { value: "b" } });

    expect(sendBytes).toHaveBeenCalledWith("\x02");
    expect(sendBytes).not.toHaveBeenCalledWith("b");
  });

  it("disarms the Ctrl latch when tapped again (toggle off)", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const ctrlButton = screen.getByRole("button", { name: "Ctrl" });
    fireEvent.click(ctrlButton);
    expect(ctrlButton).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(ctrlButton);
    expect(ctrlButton).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(screen.getByLabelText("Escape"));
    expect(sendBytes).toHaveBeenCalledWith("\x1b");
  });

  it("only one latch is armed at a time (Ctrl then Alt switches)", () => {
    render(<MobileTerminalChrome sendBytes={vi.fn()} />);

    const ctrlButton = screen.getByRole("button", { name: "Ctrl" });
    const altButton = screen.getByRole("button", { name: "Alt" });

    fireEvent.click(ctrlButton);
    expect(ctrlButton).toHaveAttribute("aria-pressed", "true");
    expect(altButton).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(altButton);
    expect(ctrlButton).toHaveAttribute("aria-pressed", "false");
    expect(altButton).toHaveAttribute("aria-pressed", "true");
  });

  it("does NOT call sendBytes on submit while a latch is armed with no char", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    fireEvent.click(screen.getByLabelText("Send command to terminal"));

    expect(sendBytes).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Ctrl" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });

  it("renders no reconnect control when onReconnect is omitted", () => {
    render(<MobileTerminalChrome sendBytes={vi.fn()} />);
    expect(screen.queryByLabelText("Reconnect terminal")).toBeNull();
  });

  it("calls onReconnect when the reconnect button is tapped", () => {
    const onReconnect = vi.fn();
    render(<MobileTerminalChrome sendBytes={vi.fn()} onReconnect={onReconnect} />);

    const button = screen.getByLabelText("Reconnect terminal");
    fireEvent.click(button);
    expect(onReconnect).toHaveBeenCalledTimes(1);
  });

  // G4: the special-key bar must be a SINGLE horizontally-scrollable strip (not
  // a flex-wrap that grows to 3-4 rows and eats the terminal's vertical space),
  // and every latch/key cap must meet the 44px tap floor.
  describe("G4 — scrollable key strip + 44px tap targets", () => {
    it("the latch+key-bar row scrolls horizontally instead of wrapping", () => {
      render(<MobileTerminalChrome sendBytes={vi.fn()} />);
      const ctrlButton = screen.getByRole("button", { name: "Ctrl" });
      const row = ctrlButton.closest("div");
      expect(row).not.toBeNull();
      expect(row!.className).toContain("overflow-x-auto");
      expect(row!.className).not.toContain("flex-wrap");
    });

    it("latch buttons (Ctrl/Alt) meet the 44px tap floor", () => {
      render(<MobileTerminalChrome sendBytes={vi.fn()} />);
      expect(screen.getByRole("button", { name: "Ctrl" }).className).toContain("min-tap-44");
      expect(screen.getByRole("button", { name: "Alt" }).className).toContain("min-tap-44");
    });

    it("special key caps meet the 44px tap floor", () => {
      render(<MobileTerminalChrome sendBytes={vi.fn()} />);
      expect(screen.getByLabelText("Escape").className).toContain("min-tap-44");
      expect(screen.getByLabelText("Arrow up").className).toContain("min-tap-44");
    });
  });

  it("does not send a provisional IME composition", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const input = screen.getByLabelText("Terminal command input");
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: "provisional" } });
    fireEvent.click(screen.getByLabelText("Send command to terminal"));

    expect(sendBytes).not.toHaveBeenCalled();
    expect(input).toHaveValue("provisional");
  });

  it("retires the submitted IME generation so delayed events cannot mutate current input", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);

    const retiredInput = screen.getByLabelText("Terminal command input");
    fireEvent.compositionStart(retiredInput);
    fireEvent.change(retiredInput, { target: { value: "echo composed" } });
    fireEvent.compositionEnd(retiredInput, { target: { value: "echo composed" } });
    fireEvent.click(screen.getByLabelText("Send command to terminal"));

    expect(sendBytes).toHaveBeenCalledTimes(1);
    expect(sendBytes).toHaveBeenCalledWith("echo composed\r");
    const currentInput = screen.getByLabelText("Terminal command input");
    expect(currentInput).not.toBe(retiredInput);
    fireEvent.change(currentInput, { target: { value: "again" } });
    fireEvent.change(retiredInput, { target: { value: "echo composed" } });
    expect(currentInput).toHaveValue("again");
    expect(sendBytes).toHaveBeenCalledTimes(1);
  });

  it("does not compose a Ctrl character twice when compositionend is followed by input", () => {
    const sendBytes = vi.fn();
    render(<MobileTerminalChrome sendBytes={sendBytes} />);
    fireEvent.click(screen.getByRole("button", { name: "Ctrl" }));
    const input = screen.getByLabelText("Ctrl+…");
    fireEvent.compositionStart(input);
    fireEvent.compositionEnd(input, { target: { value: "b" } });
    fireEvent.change(input, { target: { value: "b" } });
    expect(sendBytes).toHaveBeenCalledTimes(1);
    expect(sendBytes).toHaveBeenCalledWith("\x02");
  });

  it("does not suppress a later plain edit equal to a completed composition", () => {
    render(<MobileTerminalChrome sendBytes={vi.fn()} />);
    const input = screen.getByLabelText("Terminal command input");
    fireEvent.compositionStart(input);
    fireEvent.compositionEnd(input, { target: { value: "a" } });
    fireEvent.change(input, { target: { value: "" } });
    fireEvent.change(input, { target: { value: "a" } });
    expect(input).toHaveValue("a");
  });
});
